package mockserver

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"strconv"
	"strings"
)

// rulesSuffix marks the optional file that makes a fixture respond to request
// parameters: "a.rules.json" applies to "a.json".
const rulesSuffix = ".rules.json"

// privatePrefix marks item fields that rules can match on but that are removed
// from responses.
const privatePrefix = "_"

// Kinds of match a filter can use.
const (
	matchContains = "contains" // the field contains the value, ignoring case
	matchWords    = "words"    // the field contains every word, ignoring case
	matchEquals   = "equals"   // the field, or one of its elements, is the value
)

var (
	errInvalidRequest = errors.New("the request body or a filter parameter is invalid")
	errInvalidCursor  = errors.New("the cursor is invalid")
)

// rules describes how to filter and page the list inside a fixture.
type rules struct {
	List    string   `json:"list"` // the response field holding the list
	Filters []filter `json:"filters"`
	Paging  *paging  `json:"paging"`
}

type filter struct {
	Param string `json:"param"`
	Field string `json:"field"` // dots reach into nested objects
	Match string `json:"match"`
}

type paging struct {
	Size            int    `json:"size"`
	CursorParam     string `json:"cursor_param"`
	NextCursorField string `json:"next_cursor_field"`
	TotalField      string `json:"total_field"` // optional
}

func (r rules) validate() error {
	if r.List == "" {
		return errors.New("list is required")
	}
	for _, f := range r.Filters {
		if f.Param == "" || f.Field == "" {
			return errors.New("a filter needs param and field")
		}
		if f.Match != matchContains && f.Match != matchWords && f.Match != matchEquals {
			return errors.New("match must be contains, words or equals")
		}
	}
	if p := r.Paging; p != nil && (p.Size < 1 || p.CursorParam == "" || p.NextCursorField == "") {
		return errors.New("paging needs a positive size, cursor_param and next_cursor_field")
	}
	return nil
}

// dynamicFixture is a fixture with rules.
type dynamicFixture struct {
	rules    rules
	envelope map[string]any // the response without its list
	items    []item
}

type item struct {
	fields map[string]any
	public json.RawMessage // fields without the private ones
}

func newDynamicFixture(body, rulesBody []byte) (*dynamicFixture, error) {
	d := &dynamicFixture{}
	if err := decodeJSON(rulesBody, &d.rules, true); err != nil {
		return nil, err
	}
	if err := d.rules.validate(); err != nil {
		return nil, err
	}
	if err := decodeJSON(body, &d.envelope, false); err != nil {
		return nil, err
	}
	list, ok := d.envelope[d.rules.List].([]any)
	if !ok {
		return nil, fmt.Errorf("the fixture has no list named %q", d.rules.List)
	}
	delete(d.envelope, d.rules.List)
	for _, element := range list {
		fields, ok := element.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%q must contain only objects", d.rules.List)
		}
		public := maps.Clone(fields)
		maps.DeleteFunc(public, func(name string, _ any) bool { return strings.HasPrefix(name, privatePrefix) })
		encoded, err := json.Marshal(public)
		if err != nil {
			return nil, err
		}
		d.items = append(d.items, item{fields: fields, public: encoded})
	}
	return d, nil
}

// respond builds the response for one request. Parameters come from the query
// string or, failing that, from the top level of a JSON object in body.
func (d *dynamicFixture) respond(query url.Values, body []byte) ([]byte, error) {
	var bodyParams map[string]any
	if len(bytes.TrimSpace(body)) > 0 {
		if err := decodeJSON(body, &bodyParams, false); err != nil {
			return nil, errInvalidRequest
		}
	}
	param := func(name string) (string, bool, error) {
		if query.Has(name) {
			return query.Get(name), true, nil
		}
		value, ok := bodyParams[name]
		if !ok || value == nil {
			return "", false, nil
		}
		text, ok := scalar(value)
		if !ok {
			return "", false, errInvalidRequest
		}
		return text, true, nil
	}

	matched := d.items
	for _, f := range d.rules.Filters {
		want, present, err := param(f.Param)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		var kept []item
		for _, it := range matched {
			if f.matches(it.fields, want) {
				kept = append(kept, it)
			}
		}
		matched = kept
	}

	response := maps.Clone(d.envelope)
	if p := d.rules.Paging; p != nil {
		cursor, present, err := param(p.CursorParam)
		if err != nil {
			return nil, err
		}
		offset := 0
		if present {
			if offset, err = decodeCursor(cursor); err != nil || offset >= len(matched) {
				return nil, errInvalidCursor
			}
		}
		if p.TotalField != "" {
			response[p.TotalField] = len(matched)
		}
		end := min(offset+p.Size, len(matched))
		if end < len(matched) {
			response[p.NextCursorField] = encodeCursor(end)
		}
		matched = matched[offset:end]
	}
	list := make([]json.RawMessage, len(matched)) // not nil, so it encodes as []
	for i, it := range matched {
		list[i] = it.public
	}
	response[d.rules.List] = list
	return json.Marshal(response)
}

func (f filter) matches(fields map[string]any, want string) bool {
	var value any = fields
	for _, name := range strings.Split(f.Field, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return false
		}
		value = object[name]
	}
	if f.Match == matchEquals {
		elements, ok := value.([]any)
		if !ok {
			elements = []any{value}
		}
		for _, element := range elements {
			if text, ok := scalar(element); ok && text == want {
				return true
			}
		}
		return false
	}

	text, ok := value.(string)
	if !ok {
		return false
	}
	text, want = strings.ToLower(text), strings.ToLower(want)
	if f.Match == matchContains {
		return strings.Contains(text, want)
	}
	for _, word := range strings.Fields(want) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// scalar returns the text of a JSON string or number.
func scalar(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	}
	return "", false
}

// The cursor format belongs to this mock. Clients must treat it as opaque.
const cursorPrefix = "mock-offset:"

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + strconv.Itoa(offset)))
}

func decodeCursor(cursor string) (int, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, errInvalidCursor
	}
	digits, ok := strings.CutPrefix(string(decoded), cursorPrefix)
	offset, err := strconv.Atoi(digits)
	if !ok || err != nil || offset < 1 {
		return 0, errInvalidCursor
	}
	return offset, nil
}

// decodeJSON decodes exactly one JSON value, keeping numbers exact.
func decodeJSON(data []byte, target any, strict bool) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}
