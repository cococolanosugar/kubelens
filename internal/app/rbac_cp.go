package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/crashlog"
	"github.com/xushc/kubelens/internal/kube"
)

// PodFileSource copies files to and from a container over exec tar.
type PodFileSource interface {
	DownloadPodFile(ctx context.Context, namespace, pod, container, remotePath string) ([]byte, string, error)
	UploadPodFile(ctx context.Context, namespace, pod, container, remoteDir, fileName string, content []byte) error
}

// RBACSource checks the caller's permissions via SelfSubjectRulesReview.
type RBACSource interface {
	SelfSubjectRules(ctx context.Context, namespace string) ([]kube.AccessRule, bool, error)
}

type rbacAnswer struct {
	gen        int
	namespace  string
	rules      []kube.AccessRule
	incomplete bool
	err        error
}

type cpAnswer struct {
	gen   int
	what  string
	data  []byte
	name  string
	local string
	err   error
}

// ── Pod File Copy (Download / Upload) ──────────────────────────────────────

func (s *State) openPodCopy(ns, pod string) {
	if s.phase != phaseLive {
		return
	}
	if s.modalOpen || s.editing || s.diffOpen || s.applyBusy || s.upgradeOpen || s.historyOpen {
		s.status = "finish the change this window shows first"
		return
	}
	container := ""
	if s.detail != nil && s.detail.Namespace == ns && s.detail.Name == pod && len(s.detail.Containers) > 0 {
		container = s.detail.Containers[0].Name
	}
	s.cpOpen = true
	s.cpNamespace, s.cpPod, s.cpContainer = ns, pod, container
	if s.cpRemotePath == "" {
		s.cpRemotePath = "/etc/hosts"
	}
	s.cpLocalPath = ""
	s.cpBusy, s.cpErr, s.cpMsg = false, "", ""
}

func (s *State) closePodCopy() {
	s.cpOpen, s.cpBusy = false, false
	s.cpErr, s.cpMsg = "", ""
}

func (s *State) runPodDownload() {
	src, ok := s.src.(PodFileSource)
	if !ok {
		s.cpErr = "copying files needs a live cluster connection"
		return
	}
	remote := strings.TrimSpace(s.cpRemotePath)
	if remote == "" {
		s.cpErr = "remote file path is required"
		return
	}
	s.cpBusy, s.cpErr, s.cpMsg = true, "", ""
	gen, ctx := s.gen, s.ctx
	ns, pod, container, localTarget := s.cpNamespace, s.cpPod, s.cpContainer, strings.TrimSpace(s.cpLocalPath)
	wake := s.wake
	go func() {
		data, name, err := src.DownloadPodFile(ctx, ns, pod, container, remote)
		ans := cpAnswer{gen: gen, data: data, name: name, local: localTarget, err: err}
		if err == nil {
			ans.what = "download"
		}
		s.cpAnswers <- ans
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) runPodUpload() {
	src, ok := s.src.(PodFileSource)
	if !ok {
		s.cpErr = "uploading files needs a live cluster connection"
		return
	}
	local := strings.TrimSpace(s.cpLocalPath)
	remoteDir := strings.TrimSpace(s.cpRemotePath)
	if local == "" {
		s.cpErr = "local file path is required"
		return
	}
	if remoteDir == "" {
		remoteDir = "/tmp"
	}
	fileName := filepath.Base(local)
	s.cpBusy, s.cpErr, s.cpMsg = true, "", ""
	gen, ctx := s.gen, s.ctx
	ns, pod, container := s.cpNamespace, s.cpPod, s.cpContainer
	wake := s.wake
	go func() {
		data, err := os.ReadFile(local)
		if err == nil {
			err = src.UploadPodFile(ctx, ns, pod, container, remoteDir, fileName, data)
		}
		s.cpAnswers <- cpAnswer{
			gen:  gen,
			what: "upload",
			name: fileName + " → " + remoteDir,
			err:  err,
		}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) browseUploadFile() {
	if s.pickPaths == nil {
		return
	}
	pick, wake := s.pickPaths, s.wake
	go func() {
		paths, err := pick("Choose file to upload to Pod", false)
		s.dialogAnswers <- dialogAnswer{kind: "cp-upload-pick", paths: paths, err: err}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) saveDownloadedPodFile(name string, data []byte, localTarget string) {
	if localTarget != "" {
		if err := os.WriteFile(localTarget, data, 0o600); err != nil {
			s.cpErr = err.Error()
			return
		}
		s.cpMsg = "saved to " + localTarget
		s.status = "copied " + name + " to " + localTarget
		return
	}
	if s.saveFile == nil {
		s.cpErr = "enter a local save path (no desktop file dialog available)"
		return
	}
	save, wake := s.saveFile, s.wake
	go func() {
		saved, err := save(name, data)
		s.dialogAnswers <- dialogAnswer{kind: "cp-save-file", path: saved, err: err}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) podCopyModal(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, s.tr("Copy files with Pod")).FontSize(16).Bold()
	ui.Text(c, s.cpNamespace+"/"+s.cpPod).FontSize(11).TextColor(t.TextMuted)
	ui.Divider(c)
	ui.Column(c).Gap(10).Width(480).Children(func() {
		modeIdx := 0
		if s.cpUploadMode {
			modeIdx = 1
		}
		if ui.Segmented(c, &modeIdx, s.tr("Download from Pod"), s.tr("Upload to Pod")).Changed() {
			s.cpUploadMode = modeIdx == 1
			s.cpErr, s.cpMsg = "", ""
		}
		ui.TextInput(c, &s.cpContainer).Label(s.tr("Container (empty = default)")).FillWidth()
		if !s.cpUploadMode {
			ui.TextInput(c, &s.cpRemotePath).Label(s.tr("Remote file path in container")).
				Placeholder("/etc/hosts").FillWidth().AutoFocus()
			ui.TextInput(c, &s.cpLocalPath).Label(s.tr("Local save path (optional if using Save dialog)")).
				Placeholder(`C:\temp\hosts.txt`).FillWidth()
		} else {
			ui.Row(c).Gap(6).AlignItems(ui.End).FillWidth().Children(func() {
				ui.TextInput(c, &s.cpLocalPath).Label(s.tr("Local file path")).
					Placeholder(`C:\temp\debug.conf`).Grow(1).AutoFocus()
				if s.pickPaths != nil {
					if ui.Button(c, s.tr("Browse…")).Clicked() {
						s.browseUploadFile()
					}
				}
			})
			ui.TextInput(c, &s.cpRemotePath).Label(s.tr("Target directory in container")).
				Placeholder("/tmp").FillWidth()
		}
		if s.cpErr != "" {
			ui.Text(c, s.cpErr).FontSize(11).TextColor(t.Danger).MaxWidth(480)
		}
		if s.cpMsg != "" {
			ui.Text(c, s.cpMsg).FontSize(11).TextColor(t.Success).MaxWidth(480)
		}
	})
	ui.Divider(c)
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c, s.tr("Close")).Clicked() {
			s.closePodCopy()
		}
		if !s.cpUploadMode {
			btn := ui.PrimaryButton(c, s.tr("Download"))
			if s.cpBusy {
				btn.Disabled(true)
			}
			if btn.Clicked() {
				s.runPodDownload()
			}
		} else {
			btn := ui.PrimaryButton(c, s.tr("Upload"))
			if s.cpBusy {
				btn.Disabled(true)
			}
			if btn.Clicked() {
				s.runPodUpload()
			}
		}
	})
}

// ── SelfSubjectRulesReview RBAC Inspector ──────────────────────────────────

func (s *State) openRBACCheck() {
	if s.phase != phaseLive {
		return
	}
	ns := watchedNamespace(s.nsValue)
	if ns == "" {
		ns = "default"
	}
	s.rbacNamespace = ns
	s.rbacOpen = true
	s.queryRBACRules()
}

func (s *State) closeRBACCheck() {
	s.rbacOpen = false
	s.rbacLoading = false
}

func (s *State) queryRBACRules() {
	src, ok := s.src.(RBACSource)
	if !ok {
		s.rbacErr = "RBAC self-check needs a live Kubernetes connection"
		return
	}
	ns := strings.TrimSpace(s.rbacNamespace)
	if ns == "" {
		ns = "default"
	}
	s.rbacLoading, s.rbacErr = true, ""
	gen, ctx, wake := s.gen, s.ctx, s.wake
	go func() {
		rules, incomplete, err := src.SelfSubjectRules(ctx, ns)
		s.rbacAnswers <- rbacAnswer{gen: gen, namespace: ns, rules: rules, incomplete: incomplete, err: err}
		if wake != nil {
			wake()
		}
	}()
}

func (s *State) rbacModal(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(8).Width(620).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, s.tr("My RBAC permissions")).FontSize(16).Bold()
			ui.Text(c, "SelfSubjectRulesReview · "+s.active).FontSize(11).TextColor(t.TextMuted)
		})
	})
	ui.Divider(c)
	ui.Row(c).Gap(8).AlignItems(ui.End).Width(620).Children(func() {
		ui.TextInput(c, &s.rbacNamespace).Label(s.tr("Namespace")).Width(220)
		if ui.Button(c, s.tr("Check permissions")).Disabled(s.rbacLoading).Clicked() {
			s.queryRBACRules()
		}
		if s.rbacLoading {
			ui.Text(c, s.tr("querying…")).FontSize(11).TextColor(t.TextMuted)
		}
	})
	if s.rbacErr != "" {
		ui.Text(c, s.rbacErr).FontSize(11).TextColor(t.Danger).MaxWidth(620)
	}
	if s.rbacIncomplete {
		ui.Text(c, s.tr("Results may be incomplete according to the API server.")).FontSize(11).TextColor(t.Warning)
	}
	ui.Scroll(c).MaxHeight(360).Children(func() {
		ui.Column(c).Gap(5).Width(620).Children(func() {
			if len(s.rbacRules) == 0 && !s.rbacLoading && s.rbacErr == "" {
				ui.Text(c, s.tr("No resource rules returned for this namespace.")).FontSize(12).TextColor(t.TextMuted)
				return
			}
			for _, r := range s.rbacRules {
				ui.Column(c).Gap(2).Padding(6, 10).Radius(6).Border(1, t.Border).Background(t.Background).FillWidth().Children(func() {
					ui.Text(c, r.Verbs).Font("monospace").FontSize(11).Bold()
					target := r.APIGroups + " / " + r.Resources
					if r.NonResourceURLs != "" {
						target = "URLs: " + r.NonResourceURLs
					}
					ui.Text(c, target).Font("monospace").FontSize(10.5).TextColor(t.TextMuted)
					if r.ResourceNames != "" {
						ui.Text(c, "names: "+r.ResourceNames).Font("monospace").FontSize(10).TextColor(t.TextMuted)
					}
				})
			}
		})
	})
	ui.Divider(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, s.tr("Close")).Clicked() {
			s.closeRBACCheck()
		}
	})
}

func (s *State) flushPhase3() {
	for drained := false; !drained; {
		select {
		case ans := <-s.rbacAnswers:
			if ans.gen == s.gen {
				s.rbacLoading = false
				if ans.err != nil {
					s.rbacErr = ans.err.Error()
					crashlog.Errorf("SelfSubjectRulesReview: %v", ans.err)
				} else {
					s.rbacErr, s.rbacRules, s.rbacIncomplete = "", ans.rules, ans.incomplete
				}
			}
		case ans := <-s.cpAnswers:
			if ans.gen == s.gen {
				s.cpBusy = false
				if ans.err != nil {
					s.cpErr = ans.err.Error()
					crashlog.Errorf("pod copy %s: %v", ans.what, ans.err)
				} else if ans.what == "download" {
					s.saveDownloadedPodFile(ans.name, ans.data, ans.local)
				} else {
					s.cpMsg = "uploaded " + ans.name
					s.status = "uploaded " + ans.name
				}
			}
		default:
			drained = true
		}
	}
}
