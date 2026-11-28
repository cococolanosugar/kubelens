package app

import (
	"context"
	"fmt"
	"time"

	"github.com/xushc/kubelens/internal/kube"
	"github.com/xushc/kubelens/internal/model"
)

// MetricsServerSource reads live node and pod usage from metrics.k8s.io/v1beta1.
type MetricsServerSource interface {
	LiveMetrics(ctx context.Context) (model.ClusterMetricsSnapshot, error)
}

type liveMetricsAnswer struct {
	gen  int
	snap model.ClusterMetricsSnapshot
	err  error
}

const liveMetricsEvery = 15 * time.Second

func (s *State) tickLiveMetrics() {
	if s.phase != phaseLive || s.src == nil || s.liveBusy {
		return
	}
	src, ok := s.src.(MetricsServerSource)
	if !ok {
		return
	}
	if !s.liveAsked.IsZero() && time.Since(s.liveAsked) < liveMetricsEvery {
		return
	}
	s.liveBusy = true
	s.liveAsked = time.Now()
	gen := s.gen
	ctx := s.ctx
	wake := s.wake
	ch := s.liveAsk
	go func() {
		qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		snap, err := src.LiveMetrics(qctx)
		ch <- liveMetricsAnswer{gen: gen, snap: snap, err: err}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) flushLiveMetrics() {
	for drained := false; !drained; {
		select {
		case ans := <-s.liveAsk:
			if ans.gen != s.gen {
				continue
			}
			s.liveBusy = false
			if ans.err != nil {
				continue
			}
			wasAvail := s.liveMetrics.Available
			s.liveMetrics = ans.snap
			if wasAvail != ans.snap.Available {
				s.hiddenGen++
			}
		default:
			drained = true
		}
	}
}

func (s *State) liveUsageForRow(row model.Row, kind string) (model.ResourceUsage, bool) {
	if !s.liveMetrics.Available {
		return model.ResourceUsage{}, false
	}
	switch kind {
	case kube.KindNodes:
		u, ok := s.liveMetrics.Nodes[row.Name]
		return u, ok
	case kube.KindPods:
		key := row.Name
		if row.Namespace != "" {
			key = row.Namespace + "/" + row.Name
		}
		u, ok := s.liveMetrics.Pods[key]
		return u, ok
	default:
		return model.ResourceUsage{}, false
	}
}

func (s *State) liveClusterTotals(nodes []model.Row) (cpuCores float64, memBytes float64, ok bool) {
	if !s.liveMetrics.Available || len(s.liveMetrics.Nodes) == 0 {
		return 0, 0, false
	}
	var cpuMillis int64
	var mem int64
	if len(nodes) > 0 {
		for _, n := range nodes {
			if u, found := s.liveMetrics.Nodes[n.Name]; found {
				cpuMillis += u.CPUMillis
				mem += u.MemBytes
				ok = true
			}
		}
	} else {
		for _, u := range s.liveMetrics.Nodes {
			cpuMillis += u.CPUMillis
			mem += u.MemBytes
			ok = true
		}
	}
	return float64(cpuMillis) / 1000, float64(mem), ok
}

func formatCPUUsageCompact(millis int64) string {
	if millis <= 0 {
		return "0m"
	}
	if millis >= 1000 {
		return fmt.Sprintf("%.2f", float64(millis)/1000)
	}
	return fmt.Sprintf("%dm", millis)
}

func formatMemUsageCompact(b int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case b >= gib:
		return fmt.Sprintf("%.1fGi", float64(b)/float64(gib))
	case b >= mib:
		return fmt.Sprintf("%.0fMi", float64(b)/float64(mib))
	case b >= kib:
		return fmt.Sprintf("%.0fKi", float64(b)/float64(kib))
	default:
		return fmt.Sprintf("%dB", b)
	}
}
