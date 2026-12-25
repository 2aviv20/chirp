package integration

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

var perfDuration = flag.Duration("perf", 0, "run TestThroughput for this long, such as 30s")

// perfCase is one request and the result it must produce.
type perfCase struct {
	target string
	ids    []int
	total  int // 0 for lookups, which have no total
}

type perfResult struct {
	sent, succeeded int
	elapsed         time.Duration
	latencies       []time.Duration // successful requests only, sorted
	firstError      error
}

// TestThroughput sends lookups and searches at their required rates, at the
// same time, over real loopback connections.
func TestThroughput(t *testing.T) {
	if *perfDuration <= 0 {
		t.Skip("set -perf 30s to run")
	}
	api := newAPI(t, startMock(t, buildMock(t)))
	server := httptest.NewServer(api)
	defer server.Close()
	cursor := url.QueryEscape(getPage(t, api, "/v1/search?place_id=1").NextCursor)

	workloads := []struct {
		name  string
		rate  int // requests per second
		cases []perfCase
	}{
		{"lookup", 20, []perfCase{
			{"/v1/places?q=exam", []int{1}, 0},
			{"/v1/hashtags?q=SAM", []int{4}, 0},
			{"/v1/people?q=user", []int{5, 6}, 0},
			{"/v1/places?q=nothing", []int{}, 0},
		}},
		{"search", 5, []perfCase{
			{"/v1/search?place_id=1", []int{107, 106}, 5},
			{"/v1/search?place_id=1&cursor=" + cursor, []int{105, 103}, 5},
			{"/v1/search?hashtag_id=3", []int{107, 105}, 3},
			{"/v1/search?q=quiet+morning", []int{107, 105}, 2},
		}},
	}

	results := make([]perfResult, len(workloads))
	var wg sync.WaitGroup
	for i, w := range workloads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = runWorkload(server.URL, w.rate, *perfDuration, w.cases)
		}()
	}
	wg.Wait()

	t.Logf("clock step: %s", clockStep())
	for i, w := range workloads {
		r := results[i]
		throughput := float64(r.succeeded) / r.elapsed.Seconds()
		t.Logf("%s: target %d/s, achieved %.2f/s over %s, %d ok, %d failed, p50 %s, p95 %s, p99 %s, max %s",
			w.name, w.rate, throughput, r.elapsed.Round(time.Millisecond), r.succeeded, r.sent-r.succeeded,
			percentile(r.latencies, 50), percentile(r.latencies, 95), percentile(r.latencies, 99), percentile(r.latencies, 100))
		if r.firstError != nil {
			t.Errorf("%s: first failure: %v", w.name, r.firstError)
		}
		if throughput < 0.99*float64(w.rate) {
			t.Errorf("%s: achieved %.2f/s, want %d/s", w.name, throughput, w.rate)
		}
	}
}

// runWorkload starts requests on a fixed schedule. A slow response never delays
// the next request, so slowness cannot hide by lowering the load.
func runWorkload(baseURL string, rate int, duration time.Duration, cases []perfCase) perfResult {
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 32}}
	defer client.CloseIdleConnections()

	result := perfResult{sent: int(duration.Seconds() * float64(rate))}
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := time.Now()
	for i := range result.sent {
		time.Sleep(time.Until(start.Add(time.Duration(i) * time.Second / time.Duration(rate))))
		wg.Add(1)
		go func() {
			defer wg.Done()
			latency, err := send(client, baseURL, cases[i%len(cases)])
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if result.firstError == nil {
					result.firstError = err
				}
				return
			}
			result.succeeded++
			result.latencies = append(result.latencies, latency)
		}()
	}
	wg.Wait()
	// The last request starts before the period ends, so count the whole
	// period; otherwise the rate would be overstated.
	result.elapsed = max(time.Since(start), duration)
	slices.Sort(result.latencies)
	return result
}

// send measures one request up to the last byte, then checks the response.
func send(client *http.Client, baseURL string, c perfCase) (time.Duration, error) {
	start := time.Now()
	resp, err := client.Get(baseURL + c.target)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	latency := time.Since(start)
	if err != nil {
		return 0, err
	}
	var p page
	if err := json.Unmarshal(body, &p); err != nil {
		return 0, fmt.Errorf("%s: invalid JSON: %w", c.target, err)
	}
	ids := []int{}
	for _, item := range p.Data {
		ids = append(ids, item.ID)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" ||
		p.Data == nil || !reflect.DeepEqual(ids, c.ids) || p.Total != c.total {
		return 0, fmt.Errorf("%s: unexpected response %d %s", c.target, resp.StatusCode, body)
	}
	return latency, nil
}

// percentile uses the nearest-rank method on sorted values.
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[max(int(math.Ceil(p/100*float64(len(sorted))))-1, 0)]
}

// clockStep returns the smallest difference the clock can show, which on
// Windows can be close to the latencies measured here.
func clockStep() time.Duration {
	smallest := time.Hour
	for range 20 {
		start := time.Now()
		elapsed := time.Since(start)
		for elapsed == 0 {
			elapsed = time.Since(start)
		}
		smallest = min(smallest, elapsed)
	}
	return smallest
}

func TestPercentile(t *testing.T) {
	var values []time.Duration
	for i := 1; i <= 200; i++ {
		values = append(values, time.Duration(i))
	}
	for p, want := range map[float64]time.Duration{50: 100, 95: 190, 99: 198, 100: 200} {
		if got := percentile(values, p); got != want {
			t.Errorf("p%v = %d, want %d", p, got, want)
		}
	}
	if percentile(nil, 99) != 0 || percentile(values[:1], 50) != 1 {
		t.Error("wrong result for zero or one value")
	}
}
