package upstream

import (
	"context"
	"errors"
	"strings"
	"testing"

	"chirp-api/internal/config"
	"chirp-api/internal/model"
)

const prefix = "open session: the upstream blocked the request (status 403)"

func blockedError(t *testing.T, contentType, body string) string {
	t.Helper()
	client, requests := serve(t, respond(403, body, "Content-Type", contentType, "Set-Cookie", "id=SENTINEL"))
	err := client.CheckAccess(context.Background())
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("%s: err = %v, want ErrForbidden", body, err)
	}
	if *requests != 1 {
		t.Errorf("%s: sent %d requests, want 1", body, *requests)
	}
	return err.Error()
}

func TestForbiddenDetails(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":"client_blocked"}`:                                                 `: error "client_blocked"`,
		`{"error":"client_blocked","message":"Not allowed."}`:                        `: error "client_blocked", message "Not allowed."`,
		`{"error":{"code":"device_validation_required","message":"Validate first"}}`: `: code "device_validation_required", message "Validate first"`,
		`{"code":1020,"message":"Access denied"}`:                                    `: code "1020", message "Access denied"`,
		`{"message":"line one\r\n\tline\u0000 two\u001b[31m"}`:                       `: message "line one line two[31m"`,
		`{"reason":"SENTINEL","detail":{"x":"SENTINEL"}}`:                            `: unrecognised error fields: detail, reason`,
		`{"error":["SENTINEL"],"abc123SENTINEL":1}`:                                  `: unrecognised error fields: error`,
		`{"error":{"other":"SENTINEL"}}`:                                             `: unrecognised error fields: error`,
		`{"error":null,"message":""}`:                                                `: unrecognised error fields: error, message`,
		`{}`:                                                                         ``, `[]`: ``, `null`: ``, `"SENTINEL"`: ``, `{"error":`: ``, ``: ``,
	} {
		if got := blockedError(t, "application/json; charset=utf-8", body); got != prefix+want {
			t.Errorf("%s:\ngot  %s\nwant %s", body, got, prefix+want)
		}
	}
	if got := blockedError(t, "application/problem+json", `{"code":"x"}`); got != prefix+`: code "x"` {
		t.Errorf("problem+json: %s", got)
	}
	if got := blockedError(t, "text/html", `{"error":"SENTINEL"}`); got != prefix {
		t.Errorf("a body that is not JSON was used: %s", got)
	}
}

// Every value here is invented. SENTINEL marks what must not be shown.
func TestForbiddenDetailsHideSensitiveValues(t *testing.T) {
	for name, message := range map[string]string{
		"tester key":       "key " + dummyKey + " refused",
		"other case":       "key " + strings.ToUpper(dummyKey) + " refused",
		"inside a word":    "<" + dummyKey + ">",
		"token assignment": "token=SENTINEL refused",
		"session header":   "x-session: SENTINEL refused",
		"signature":        "x-sig: SENTINEL, x-edge-key:SENTINEL",
		"quoted JSON":      `{\"token\": \"SENTINEL\"}`,
		"cookie":           "Cookie: SENTINEL",
		"bearer":           "Authorization: Bearer SENTINEL",
		"bearer alone":     "got bearer SENTINEL",
		"random token":     "refused aB3dSENTINEL9xYz01",
		"hex token":        "refused 0123456789abcdefSENTINEL",
		"mixed letters":    "refused qWeRtYSENTINELuIoPaSdFgH",
		"URL":              "see https://example.test/?t=SENTINEL",
	} {
		got := blockedError(t, "application/json", `{"error":"blocked","message":"`+message+`"}`)
		if strings.Contains(got, "SENTINEL") || strings.Contains(strings.ToLower(got), dummyKey) {
			t.Errorf("%s: leaked: %s", name, got)
		}
		if !strings.Contains(got, `error "blocked"`) || !strings.Contains(got, hidden) {
			t.Errorf("%s: got %s", name, got)
		}
	}
	for _, address := range []string{"203.0.113.7", "2001:db8:0:0:0:0:0:7"} {
		if got := blockedError(t, "application/json", `{"message":"blocked `+address+`"}`); strings.Contains(got, address) {
			t.Errorf("address leaked: %s", got)
		}
	}
}

func TestProxyDetailsAreHidden(t *testing.T) {
	client, err := newClient("http://upstream.test", config.NewSecret(dummyKey), config.NewSecret("proxy.test:80:someone:hunter"), discard)
	if err != nil {
		t.Fatal(err)
	}
	if got := client.sanitize("proxy.test someone hunter ok"); got != "[redacted] [redacted] [redacted] ok" {
		t.Errorf("got %s", got)
	}
}

func TestLongDetailsAreCutAfterHidingSecrets(t *testing.T) {
	// The key crosses the length limit, so cutting first would leave part of it.
	message := strings.Repeat("a ", maxDetailRunes/2-4) + dummyKey + strings.Repeat(" b", 200)
	got := blockedError(t, "application/json", `{"message":"`+message+`"}`)
	if strings.Contains(got, "dummy") || !strings.HasSuffix(got, `..."`) || len(got) > len(prefix)+maxDetailRunes+30 {
		t.Errorf("got %s", got)
	}
	// A body over the limit is cut off, so it is not valid JSON.
	if got := blockedError(t, "application/json", `{"message":"`+strings.Repeat("a ", maxErrorBody)+`"}`); got != prefix {
		t.Errorf("huge body: got %d characters", len(got))
	}
}

func TestOtherStatusesKeepTheirMeaning(t *testing.T) {
	for status, want := range map[int]error{401: ErrUnauthorized, 429: model.ErrRateLimited, 500: nil} {
		client, _ := serve(t, respond(status, `{"error":"synthetic"}`, "Content-Type", "application/json"))
		err := client.CheckAccess(context.Background())
		if err == nil || (want != nil && !errors.Is(err, want)) || !strings.Contains(err.Error(), `error "synthetic"`) {
			t.Errorf("%d: err = %v", status, err)
		}
	}
}
