// Package metrics reads time series from a Prometheus, which is where a
// Kubernetes cluster keeps the numbers it does not serve over its own API: the
// kubelet and node-exporter write them, and PromQL reads them back.
//
// It speaks the HTTP API itself rather than taking a client library: one
// endpoint's worth of requests and one JSON shape are all the window needs, and
// the binary it lives in is measured in megabytes.
package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoPrometheus is what a window without a Prometheus answers with: the
// metrics page says where to point one rather than showing an empty chart.
var ErrNoPrometheus = errors.New("no Prometheus is configured")

// Point is one sample of a series.
type Point struct {
	At    time.Time
	Value float64
}

// Series is one line of an answer, with the labels that name what it measures.
type Series struct {
	Labels map[string]string
	Points []Point
}

// Name names a series in a legend: the container it belongs to, else the
// instance or the pod, else its first label that has a value.
func (s Series) Name() string {
	for _, key := range []string{"container", "instance", "pod", "node"} {
		if value := s.Labels[key]; value != "" {
			return value
		}
	}
	for key, value := range s.Labels {
		if value != "" {
			return key + "=" + value
		}
	}
	return "series"
}

// Client reads one Prometheus.
type Client struct {
	base string
	http *http.Client
}

// New returns a client of the Prometheus at address, or nil when no address is
// given: a window without one shows where to set it. The address may be written
// with or without a trailing slash.
func New(address string) *Client {
	return NewWithHTTPClient(address, nil)
}

// NewWithHTTPClient returns a Prometheus client using the supplied HTTP client
// (for example, one authenticated through the Kubernetes API server proxy).
func NewWithHTTPClient(address string, hc *http.Client) *Client {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil
	}
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	return &Client{
		base: strings.TrimSuffix(address, "/"),
		http: hc,
	}
}

// Address is the Prometheus this client reads, for a message that tells where.
func (c *Client) Address() string {
	if c == nil {
		return ""
	}
	return c.base
}

// Query runs a PromQL range query over the last window ending at end, and
// returns the series it answers with. An answer without series is not an error:
// a cluster that keeps no such metric answers exactly that.
func (c *Client) Query(ctx context.Context, query string, from, to time.Time, step time.Duration) ([]Series, error) {
	series, _, err := c.QueryWithWarnings(ctx, query, from, to, step)
	return series, err
}

// QueryWithWarnings is Query, and also what the Prometheus warned about while it
// answered: a query that named an unknown metric still succeeds, and its
// warnings are the only thing that says a chart is missing a line because the
// metric is not kept rather than because the value is zero.
func (c *Client) QueryWithWarnings(ctx context.Context, query string, from, to time.Time, step time.Duration) ([]Series, []string, error) {
	if c == nil {
		return nil, nil, ErrNoPrometheus
	}
	if step < time.Second {
		step = time.Second
	}
	values := url.Values{}
	values.Set("query", query)
	values.Set("start", strconv.FormatInt(from.Unix(), 10))
	values.Set("end", strconv.FormatInt(to.Unix(), 10))
	values.Set("step", strconv.Itoa(int(step.Seconds())))
	endpoint := c.base + "/api/v1/query_range?" + values.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("prometheus at %s: %w", c.base, err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("prometheus at %s: %w", c.base, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("prometheus at %s: %w", c.base, err)
	}

	var answer apiAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, nil, fmt.Errorf("prometheus at %s answered %s, which is not JSON: %w",
			c.base, resp.Status, err)
	}
	if answer.Status != "success" {
		message := answer.Error
		if message == "" {
			message = resp.Status
		}
		if answer.ErrorType != "" {
			message = answer.ErrorType + ": " + message
		}
		return nil, nil, fmt.Errorf("prometheus at %s: %s", c.base, message)
	}
	if answer.Data.ResultType != "matrix" {
		return nil, nil, fmt.Errorf("prometheus at %s answered a %q, want a matrix of samples",
			c.base, answer.Data.ResultType)
	}
	series := make([]Series, 0, len(answer.Data.Result))
	for _, result := range answer.Data.Result {
		points := make([]Point, 0, len(result.Values))
		for _, value := range result.Values {
			point, ok := parseSample(value)
			if !ok {
				// NaN and the infinities are how PromQL writes a gap: a line
				// leaves one where there is no value.
				continue
			}
			points = append(points, point)
		}
		if len(points) == 0 {
			continue
		}
		series = append(series, Series{Labels: result.Metric, Points: points})
	}
	return series, answer.Warnings, nil
}

// parseSample reads one [unix seconds, "value"] pair of an answer.
func parseSample(value [2]json.RawMessage) (Point, bool) {
	var at float64
	if err := json.Unmarshal(value[0], &at); err != nil {
		return Point{}, false
	}
	var text string
	if err := json.Unmarshal(value[1], &text); err != nil {
		return Point{}, false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || number != number || number > 1e308 || number < -1e308 {
		return Point{}, false
	}
	return Point{At: time.Unix(int64(at), 0), Value: number}, true
}

// apiAnswer is the shape of every Prometheus API answer.
type apiAnswer struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	// Warnings are what the Prometheus says while it answers successfully: a
	// query that names a metric this cluster keeps none of still succeeds, and
	// the warning is the only thing that tells a missing line from a zero one.
	Warnings []string `json:"warnings"`
	Data     struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string    `json:"metric"`
			Values [][2]json.RawMessage `json:"values"`
		} `json:"result"`
	} `json:"data"`
}
