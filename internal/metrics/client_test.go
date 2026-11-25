package metrics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// prometheusTest is a Prometheus that answers with body to every range query,
// and records the request it was asked.
func prometheusTest(t *testing.T, status int, body string) (*Client, **http.Request) {
	t.Helper()
	var asked *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Clone(r.Context())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return New(server.URL), &asked
}

// matrix is an answer of two series of three samples.
const matrix = `{
  "status": "success",
  "data": {
    "resultType": "matrix",
    "result": [
      {
        "metric": {"container": "app", "pod": "talker", "namespace": "kubelens-test"},
        "values": [[1764000000, "1.5"], [1764000015, "2"], [1764000030, "2.5"]]
      },
      {
        "metric": {"container": "sidecar", "pod": "talker", "namespace": "kubelens-test"},
        "values": [[1764000000, "0.5"], [1764000015, "NaN"], [1764000030, "0.25"]]
      }
    ]
  }
}`

func TestQueryReadsTheSeriesOfAnAnswer(t *testing.T) {
	client, asked := prometheusTest(t, http.StatusOK, matrix)
	from := time.Unix(1764000000, 0)
	to := from.Add(time.Minute)

	series, err := client.Query(context.Background(), `rate(container_cpu_usage_seconds_total[2m])`, from, to, 15*time.Second)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(series) != 2 {
		t.Fatalf("%d series, want two", len(series))
	}
	if got := series[0].Name(); got != "app" {
		t.Errorf("first series named %q, want app", got)
	}
	if len(series[0].Points) != 3 || series[0].Points[0].Value != 1.5 ||
		!series[0].Points[2].At.Equal(from.Add(30*time.Second)) {
		t.Errorf("first series points = %+v, want the three samples", series[0].Points)
	}
	// A NaN sample is a gap, not a point at zero.
	if len(series[1].Points) != 2 {
		t.Errorf("second series has %d points, want the two numbers", len(series[1].Points))
	}

	if asked == nil || *asked == nil {
		t.Fatal("the client made no request")
	}
	request := *asked
	if request.URL.Path != "/api/v1/query_range" {
		t.Errorf("asked %s, want /api/v1/query_range", request.URL.Path)
	}
	want := map[string]string{
		"query": `rate(container_cpu_usage_seconds_total[2m])`,
		"start": "1764000000",
		"end":   "1764000060",
		"step":  "15",
	}
	for key, value := range want {
		if got := request.URL.Query().Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

func TestQueryWithoutASeriesIsNotAnError(t *testing.T) {
	client, _ := prometheusTest(t, http.StatusOK, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	series, err := client.Query(context.Background(), "up", time.Now().Add(-time.Hour), time.Now(), time.Minute)
	if err != nil {
		t.Fatalf("Query of an empty answer: %v", err)
	}
	if len(series) != 0 {
		t.Errorf("%d series, want none", len(series))
	}
}

func TestQueryReportsWhatPrometheusRefused(t *testing.T) {
	client, _ := prometheusTest(t, http.StatusBadRequest,
		`{"status":"error","errorType":"bad_data","error":"invalid parameter \"query\": 1:1: parse error"}`)
	_, err := client.Query(context.Background(), "rate(", time.Now(), time.Now(), time.Minute)
	if err == nil {
		t.Fatal("Query of a refused answer reported no error")
	}
	for _, want := range []string{"bad_data", "parse error"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q, want it to mention %q", err, want)
		}
	}
}

func TestQueryReportsAnAnswerThatIsNotJSON(t *testing.T) {
	client, _ := prometheusTest(t, http.StatusBadGateway, "the gateway is down")
	_, err := client.Query(context.Background(), "up", time.Now(), time.Now(), time.Minute)
	if err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Fatalf("error = %v, want it to say the answer is not JSON", err)
	}
	if !strings.Contains(err.Error(), "502") {
		t.Errorf("error %q, want the status in it", err)
	}
}

func TestQueryWantsAMatrix(t *testing.T) {
	client, _ := prometheusTest(t, http.StatusOK,
		`{"status":"success","data":{"resultType":"vector","result":[]}}`)
	_, err := client.Query(context.Background(), "up", time.Now(), time.Now(), time.Minute)
	if err == nil || !strings.Contains(err.Error(), "matrix") {
		t.Fatalf("error = %v, want it to say a matrix was wanted", err)
	}
}

func TestQueryTimesOut(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, matrix)
	}))
	defer slow.Close()
	client := New(slow.URL)
	// The test does not wait five seconds to prove the client gives up.
	client.http.Timeout = 50 * time.Millisecond
	start := time.Now()
	_, err := client.Query(context.Background(), "up", time.Now(), time.Now(), time.Minute)
	if err == nil {
		t.Fatal("Query of a slow Prometheus reported no error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Query waited %s, want it to give up on the client's timeout", elapsed)
	}
}

func TestQueryIsCancelledWithItsContext(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, matrix)
	}))
	defer slow.Close()
	client := New(slow.URL)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Query(ctx, "up", time.Now(), time.Now(), time.Minute); err == nil {
		t.Fatal("Query of a cancelled context reported no error")
	}
}

func TestNoPrometheus(t *testing.T) {
	client := New("")
	if client != nil {
		t.Fatalf("New(\"\") = %+v, want nil", client)
	}
	if _, err := client.Query(context.Background(), "up", time.Now(), time.Now(), time.Minute); !errors.Is(err, ErrNoPrometheus) {
		t.Errorf("error = %v, want ErrNoPrometheus", err)
	}
}

func TestAddressKeepsWhatTheWindowWasTold(t *testing.T) {
	for _, in := range []string{"http://127.0.0.1:9090", " http://127.0.0.1:9090/ ", "http://127.0.0.1:9090/"} {
		client := New(in)
		if client == nil {
			t.Fatalf("New(%q) = nil", in)
		}
		if got := client.Address(); got != "http://127.0.0.1:9090" {
			t.Errorf("Address() = %q for %q, want it trimmed", got, in)
		}
	}
}

func TestNameOfASeriesWithoutTheUsualLabels(t *testing.T) {
	series := Series{Labels: map[string]string{"node": "worker-1"}}
	if got := series.Name(); got != "worker-1" {
		t.Errorf("Name() = %q, want the node", got)
	}
	series = Series{Labels: map[string]string{"job": "kubelens"}}
	if got := series.Name(); got != "job=kubelens" {
		t.Errorf("Name() = %q, want the first label", got)
	}
	if got := (Series{}).Name(); got != "series" {
		t.Errorf("Name() = %q, want series", got)
	}
}
