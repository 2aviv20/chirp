// Package integration tests the API against the real mock server binary.
package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"chirp-api/internal/httpapi"
	"chirp-api/internal/lookup"
	"chirp-api/internal/mockhttp"
	"chirp-api/internal/search"
)

const (
	mockSource = "../../../chirp-mock-server"
	fixtures   = "../../testdata/mock"
)

var listeningURL = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)

func buildMock(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat(mockSource); errors.Is(err, os.ErrNotExist) {
		t.Skipf("%s not found; it must sit next to chirp-api", mockSource)
	}
	binary := filepath.Join(t.TempDir(), "mockserver")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/mockserver")
	build.Dir = mockSource
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build mock server: %v\n%s", err, out)
	}
	return binary
}

// startMock runs the mock server on a free port and returns its URL.
func startMock(t *testing.T, binary string, args ...string) string {
	t.Helper()
	cmd := exec.Command(binary, append([]string{"-port", "0", "-fixtures", fixtures}, args...)...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	found := make(chan string, 1)
	go func() {
		defer close(found)
		scanner := bufio.NewScanner(stderr)
		sent := false
		// Reads to the end so the mock never blocks on a full pipe.
		for scanner.Scan() {
			if url := listeningURL.FindString(scanner.Text()); url != "" && !sent {
				found <- url
				sent = true
			}
		}
	}()
	select {
	case url := <-found:
		if url == "" {
			t.Fatal("mock server exited before listening")
		}
		return url
	case <-time.After(10 * time.Second):
		t.Fatal("mock server did not start")
	}
	return ""
}

func newAPI(t *testing.T, mockURL string) http.Handler {
	t.Helper()
	provider, err := mockhttp.New(mockURL)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httpapi.New(search.NewService(provider), lookup.NewService(provider), logger)
}

func get(api http.Handler, target string) (int, string) {
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

type page struct {
	Data       []struct{ ID int }
	NextCursor string `json:"next_cursor"`
	Total      int
}

func getPage(t *testing.T, api http.Handler, target string) page {
	t.Helper()
	status, body := get(api, target)
	var p page
	if err := json.Unmarshal([]byte(body), &p); err != nil || status != 200 {
		t.Fatalf("%s: got %d %s", target, status, body)
	}
	return p
}

func TestAgainstMockServer(t *testing.T) {
	binary := buildMock(t)
	api := newAPI(t, startMock(t, binary))

	t.Run("lookup", func(t *testing.T) {
		for target, want := range map[string]string{
			"/v1/places?q=EXAMPLE":      `{"data":[{"id":1,"label":"Exampleville","count":5}]}`,
			"/v1/places?q=%D7%A9%D7%9C": `{"data":[{"id":2,"label":"Sample Bay שלום","count":1}]}`,
			"/v1/hashtags?q=%23exam":    `{"data":[{"id":3,"label":"#example","count":3}]}`,
			"/v1/people?q=ple_user":     `{"data":[{"id":5,"label":"@example_user","count":4},{"id":6,"label":"@sample_user","count":3}]}`,
			"/v1/people?q=nobody":       `{"data":[]}`,
		} {
			if status, body := get(api, target); status != 200 || body != want {
				t.Errorf("%s: got %d %s, want %s", target, status, body, want)
			}
		}
	})

	t.Run("search follows every page", func(t *testing.T) {
		for filter, want := range map[string][]int{
			"place_id=1":                 {107, 106, 105, 103, 101},
			"hashtag_id=3":               {107, 105, 102},
			"q=morning+quiet":            {107, 105},
			"q=%D7%A9%D7%9C%D7%95%D7%9D": {104},
			"q=nothing+matches":          nil,
		} {
			var got []int
			p := getPage(t, api, "/v1/search?"+filter)
			for {
				if p.Total != len(want) {
					t.Errorf("%s: total = %d, want %d", filter, p.Total, len(want))
				}
				for _, post := range p.Data {
					got = append(got, post.ID)
				}
				if p.NextCursor == "" || len(got) > len(want) {
					break
				}
				p = getPage(t, api, "/v1/search?"+filter+"&cursor="+url.QueryEscape(p.NextCursor))
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: got %v, want %v", filter, got, want)
			}
		}
	})

	t.Run("bad search requests", func(t *testing.T) {
		for params, code := range map[string]string{
			"":                       "invalid_query",
			"place_id=1&q=x":         "invalid_query",
			"place_id=1&cursor=junk": "invalid_cursor",
		} {
			status, body := get(api, "/v1/search?"+params)
			if status != 400 || !strings.Contains(body, `"code":"`+code+`"`) {
				t.Errorf("%q: got %d %s", params, status, body)
			}
		}
	})
}

func TestMockFailures(t *testing.T) {
	binary := buildMock(t)
	for name, tc := range map[string]struct {
		status int
		code   string
		args   []string
	}{
		"empty body":         {502, "provider_error", []string{"-mode", "empty"}},
		"malformed JSON":     {502, "provider_error", []string{"-mode", "malformed"}},
		"server error":       {502, "provider_error", []string{"-mode", "error"}},
		"rate limited":       {503, "rate_limited", []string{"-status", "429"}},
		"dropped connection": {502, "provider_error", []string{"-mode", "timeout", "-timeout-hold", "50ms"}},
	} {
		t.Run(name, func(t *testing.T) {
			api := newAPI(t, startMock(t, binary, tc.args...))
			for _, target := range []string{"/v1/places?q=ex", "/v1/search?place_id=1"} {
				status, body := get(api, target)
				if status != tc.status || !strings.Contains(body, `"code":"`+tc.code+`"`) {
					t.Errorf("%s: got %d %s", target, status, body)
				}
			}
		})
	}

	t.Run("slow response", func(t *testing.T) {
		provider, err := mockhttp.New(startMock(t, binary, "-delay", "30s"))
		if err != nil {
			t.Fatal(err)
		}
		for name, call := range map[string]func(context.Context) error{
			"lookup": func(ctx context.Context) error {
				_, err := lookup.NewService(provider).Places(ctx, "ex")
				return err
			},
			"search": func(ctx context.Context) error {
				_, err := search.NewService(provider).Search(ctx, search.Query{Text: "x"})
				return err
			},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			if err := call(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s: err = %v", name, err)
			}
			cancel()
		}
	})
}
