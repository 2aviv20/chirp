package mockserver

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func benchServer(b *testing.B, items int) *Server {
	b.Helper()
	rows := make([]string, items)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":"item-%06d","text":"synthetic text %d"}`, i, i)
	}
	body := "[" + strings.Join(rows, ",") + "]"
	server, err := New(Options{Fixtures: fstest.MapFS{"items.json": {Data: []byte(body)}}})
	if err != nil {
		b.Fatal(err)
	}
	return server
}

// BenchmarkHandler measures the handler alone, without the network.
func BenchmarkHandler(b *testing.B) {
	server := benchServer(b, 100)
	for _, mode := range []Mode{ModeNormal, ModeEmpty, ModeMalformed, ModeError} {
		b.Run(string(mode), func(b *testing.B) {
			req := httptest.NewRequest(http.MethodGet, "/items?mock_mode="+string(mode), nil)
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				server.ServeHTTP(httptest.NewRecorder(), req)
			}
		})
	}
}

// BenchmarkHTTP measures concurrent round trips over loopback.
func BenchmarkHTTP(b *testing.B) {
	for _, items := range []int{10, 1000} {
		b.Run(fmt.Sprintf("items=%d", items), func(b *testing.B) {
			server := httptest.NewServer(benchServer(b, items))
			defer server.Close()
			// The default of 2 idle connections would exhaust local ports.
			client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 256}}
			defer client.CloseIdleConnections()
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					resp, err := client.Get(server.URL + "/items")
					if err != nil {
						b.Error(err)
						return
					}
					n, err := io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					if err != nil || n == 0 || resp.StatusCode != http.StatusOK {
						b.Errorf("status %d, %d bytes, err %v", resp.StatusCode, n, err)
						return
					}
				}
			})
		})
	}
}

// BenchmarkRules measures filtering and paging a 1000-item fixture.
func BenchmarkRules(b *testing.B) {
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":%d,"name":"Synthetic name %d"}`, i, i)
	}
	server, err := New(Options{Fixtures: fstest.MapFS{
		"list.json":       {Data: []byte(`{"items":[` + strings.Join(rows, ",") + `]}`)},
		"list.rules.json": {Data: []byte(listRules)},
	}})
	if err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/list?name=name+99", nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status %d", rec.Code)
		}
	}
}
