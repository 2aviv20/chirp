package mockserver

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const (
	listBody = `{"kept": "yes", "items": [
		{"id": 1, "name": "Red Apple", "group": {"id": 10}, "_tags": [7, 8]},
		{"id": 2, "name": "green apple", "group": {"id": 20}, "_tags": [8]},
		{"id": 3, "name": "Banana שלום", "group": {"id": 10}},
		{"id": 9007199254740993, "name": "Apple pie, red"}
	]}`
	listRules = `{"list": "items", "filters": [
		{"param": "name", "field": "name", "match": "contains"},
		{"param": "text", "field": "name", "match": "words"},
		{"param": "group", "field": "group.id", "match": "equals"},
		{"param": "tag", "field": "_tags", "match": "equals"}
	], "paging": {"size": 2, "cursor_param": "cursor", "next_cursor_field": "next", "total_field": "total"}}`
)

func listFixtures() fs.FS {
	return fstest.MapFS{
		"list.json":       {Data: []byte(listBody)},
		"list.rules.json": {Data: []byte(listRules)},
	}
}

type listPage struct {
	Kept  string
	Total int
	Next  *string
	Items []struct{ ID json.Number }
}

func parsePage(t *testing.T, status int, body []byte) (listPage, []string) {
	t.Helper()
	var page listPage
	if err := json.Unmarshal(body, &page); err != nil || status != http.StatusOK {
		t.Fatalf("got %d %q, %v", status, body, err)
	}
	if page.Items == nil || page.Kept != "yes" {
		t.Errorf("unexpected envelope: %s", body)
	}
	ids := []string{}
	for _, it := range page.Items {
		ids = append(ids, it.ID.String())
	}
	return page, ids
}

func post(t *testing.T, url, body string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func TestFiltersFromQueryAndBody(t *testing.T) {
	server := startServer(t, Options{Fixtures: listFixtures()})
	for _, tc := range []struct {
		query, body string
		total       int
		ids         []string
	}{
		{"", `{}`, 4, []string{"1", "2"}},
		{"name=APPLE", `{"name":"APPLE"}`, 3, []string{"1", "2"}},
		{"name=ppl", `{"name":"ppl"}`, 3, []string{"1", "2"}},
		{"name=" + url.QueryEscape("שלום"), `{"name":"שלום"}`, 1, []string{"3"}},
		{"name=red+apple", `{"name":"red apple"}`, 1, []string{"1"}},
		{"text=red+apple", `{"text":"red apple"}`, 2, []string{"1", "9007199254740993"}},
		{"group=10", `{"group":10}`, 2, []string{"1", "3"}},
		{"group=1", `{"group":1}`, 0, []string{}},
		{"tag=8", `{"tag":8}`, 2, []string{"1", "2"}},
		{"group=10&name=apple", `{"group":10,"name":"apple"}`, 1, []string{"1"}},
		{"name=nothing", `{"name":"nothing"}`, 0, []string{}},
		{"other=1", `{"other":[1],"name":null}`, 4, []string{"1", "2"}},
	} {
		getResp, getBody := get(t, server.URL+"/list?"+tc.query)
		postResp, postBody := post(t, server.URL+"/list", tc.body)
		for method, got := range map[string]struct {
			status int
			body   []byte
		}{"GET " + tc.query: {getResp.StatusCode, getBody}, "POST " + tc.body: {postResp.StatusCode, postBody}} {
			page, ids := parsePage(t, got.status, got.body)
			if page.Total != tc.total || !reflect.DeepEqual(ids, tc.ids) {
				t.Errorf("%s: total %d, ids %v; want %d, %v", method, page.Total, ids, tc.total, tc.ids)
			}
			if strings.Contains(string(got.body), "_tags") {
				t.Errorf("%s: private field sent: %s", method, got.body)
			}
		}
	}
}

func TestPagingVisitsEveryItemOnce(t *testing.T) {
	server := startServer(t, Options{Fixtures: listFixtures()})
	for filter, want := range map[string][]string{
		"name=apple": {"1", "2", "9007199254740993"},
		"":           {"1", "2", "3", "9007199254740993"}, // ends exactly on a page boundary
	} {
		var all []string
		target := server.URL + "/list?" + filter
		for pages := 0; ; pages++ {
			if pages > 5 {
				t.Fatal("paging does not end")
			}
			resp, body := get(t, target)
			page, ids := parsePage(t, resp.StatusCode, body)
			if len(ids) == 0 || page.Total != len(want) {
				t.Errorf("%q: %d items, total %d", filter, len(ids), page.Total)
			}
			all = append(all, ids...)
			if page.Next == nil {
				break
			}
			target = server.URL + "/list?" + filter + "&cursor=" + url.QueryEscape(*page.Next)
		}
		if !reflect.DeepEqual(all, want) {
			t.Errorf("%q: got %v, want %v", filter, all, want)
		}
	}
}

func TestRulesRejectBadRequests(t *testing.T) {
	server := startServer(t, Options{Fixtures: listFixtures()})
	for _, cursor := range []string{"", "!", "abc", encodeCursor(0), encodeCursor(-1), encodeCursor(4), encodeCursor(99)} {
		resp, body := get(t, server.URL+"/list?cursor="+url.QueryEscape(cursor))
		if resp.StatusCode != 400 || errorCode(t, body) != "invalid_cursor" {
			t.Errorf("cursor %q: got %d %s", cursor, resp.StatusCode, body)
		}
	}
	for _, sent := range []string{"{", "[]", `"x"`, `{} {}`, `{"name":[1]}`, `{"cursor":true}`} {
		resp, body := post(t, server.URL+"/list", sent)
		if resp.StatusCode != 400 || errorCode(t, body) != "invalid_request" {
			t.Errorf("body %q: got %d %s", sent, resp.StatusCode, body)
		}
	}
}

// Simulated failures must not depend on the request being valid.
func TestScenariosStillWorkWithRules(t *testing.T) {
	server := startServer(t, Options{Fixtures: listFixtures(), TimeoutHold: 10 * time.Millisecond})
	bad := "&cursor=bad"
	if resp, body := get(t, server.URL+"/list?mock_mode=error"+bad); resp.StatusCode != 500 || errorCode(t, body) != "simulated_error" {
		t.Errorf("error: got %d %s", resp.StatusCode, body)
	}
	if resp, body := get(t, server.URL+"/list?mock_mode=empty"+bad); resp.StatusCode != 200 || len(body) != 0 {
		t.Errorf("empty: got %d %s", resp.StatusCode, body)
	}
	if _, err := http.Get(server.URL + "/list?mock_mode=timeout" + bad); err == nil {
		t.Error("timeout: expected a dropped connection")
	}
	if resp, body := get(t, server.URL+"/list?mock_mode=malformed&name=nothing"); resp.StatusCode != 200 || len(body) == 0 || json.Valid(body) {
		t.Errorf("malformed: got %d %s", resp.StatusCode, body)
	}
	resp, body := get(t, server.URL+"/list?mock_status=429&mock_delay=5ms&name=banana")
	if resp.StatusCode != 429 || !strings.Contains(string(body), "Banana") {
		t.Errorf("status and delay: got %d %s", resp.StatusCode, body)
	}
}

func TestBadRulesAreRejectedAtStartup(t *testing.T) {
	for name, rulesBody := range map[string]string{
		"not JSON":      `{`,
		"unknown field": `{"list":"items","filter":[]}`,
		"no list":       `{}`,
		"wrong list":    `{"list":"kept"}`,
		"bad match":     `{"list":"items","filters":[{"param":"a","field":"b","match":"c"}]}`,
		"no param":      `{"list":"items","filters":[{"field":"b","match":"equals"}]}`,
		"bad page size": `{"list":"items","paging":{"size":0,"cursor_param":"c","next_cursor_field":"n"}}`,
	} {
		_, err := New(Options{Fixtures: fstest.MapFS{
			"list.json": {Data: []byte(listBody)}, "list.rules.json": {Data: []byte(rulesBody)},
		}})
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	for name, files := range map[string]fstest.MapFS{
		"rules without fixture": {"a.json": {Data: []byte(`{}`)}, "b.rules.json": {Data: []byte(listRules)}},
		"array fixture":         {"a.json": {Data: []byte(`[]`)}, "a.rules.json": {Data: []byte(listRules)}},
		"scalar items":          {"a.json": {Data: []byte(`{"items":[1]}`)}, "a.rules.json": {Data: []byte(listRules)}},
	} {
		if _, err := New(Options{Fixtures: files}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
