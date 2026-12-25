package upstream

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"chirp-api/internal/model"
)

var (
	// ErrUnauthorized means the service did not accept the key or session.
	ErrUnauthorized = errors.New("the upstream did not accept the tester key or session (status 401)")
	// ErrForbidden means the service blocked the request.
	ErrForbidden = errors.New("the upstream blocked the request (status 403)")
)

const (
	maxErrorBody   = 64 << 10
	maxDetailRunes = 200
	hidden         = "[redacted]"
)

// responseError describes a response other than 2xx, adding what a JSON body
// says about the reason.
func (c *Client) responseError(resp *http.Response) error {
	var err error
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		err = model.ErrRateLimited
	case http.StatusUnauthorized:
		err = ErrUnauthorized
	case http.StatusForbidden:
		err = ErrForbidden
	default:
		err = fmt.Errorf("the upstream returned status %d", resp.StatusCode)
	}
	if detail := c.errorDetail(resp); detail != "" {
		return fmt.Errorf("%w: %s", err, detail)
	}
	return err
}

// errorDetail returns sanitised text, or nothing if the body is not usable.
//
// The service's error format is not documented, so this reads only the common
// forms {"error": "..."}, {"error": {"code": ..., "message": ...}} and
// {"code": ..., "message": ...}. For any other object it returns field names.
func (c *Client) errorDetail(resp *http.Response) string {
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if contentType != "application/json" && !strings.HasSuffix(contentType, "+json") {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err != nil {
		return ""
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || len(fields) == 0 {
		return ""
	}

	source := fields
	var nested map[string]json.RawMessage
	if json.Unmarshal(fields["error"], &nested) == nil && nested != nil {
		source = nested
	}
	var parts []string
	for _, name := range []string{"error", "code", "message"} {
		if text := c.sanitize(scalarText(source[name])); text != "" {
			parts = append(parts, fmt.Sprintf("%s %q", name, text))
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", ")
	}

	var names []string
	for name := range fields {
		if plainName.MatchString(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	slices.Sort(names)
	return "unrecognised error fields: " + strings.Join(names[:min(len(names), 10)], ", ")
}

// scalarText returns the text of a JSON string or number, or nothing.
func scalarText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

var (
	plainName = regexp.MustCompile(`^[A-Za-z][A-Za-z_-]{0,29}$`)
	urls      = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`)
	addresses = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b|\b[0-9A-Fa-f]{0,4}(:[0-9A-Fa-f]{0,4}){3,7}\b`)
	// A sensitive name followed by a value, such as "token=x" or "Bearer x".
	assignments = regexp.MustCompile(`(?i)([\w-]*(?:token|key|session|cookie|sig|signature|secret|password|nonce|proof|authorization)["']?\s*[:=]\s*)(?:(?:bearer|basic)\s+)?[^\s,;]+`)
	bearers     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+\S+`)
	words       = regexp.MustCompile(`[A-Za-z0-9+/_=.~-]{12,}`)
)

// sanitize makes text from the service safe to show. It prefers hiding too much
// to showing a credential.
func (c *Client) sanitize(text string) string {
	// Known secrets go first, while they are still in one piece.
	for _, secret := range c.secrets {
		text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(secret)).ReplaceAllString(text, hidden)
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text)
	text = urls.ReplaceAllString(text, hidden)
	text = assignments.ReplaceAllString(text, "${1}"+hidden)
	text = bearers.ReplaceAllString(text, "${1} "+hidden)
	text = addresses.ReplaceAllString(text, hidden)
	text = words.ReplaceAllStringFunc(text, func(word string) string {
		if looksRandom(word) {
			return hidden
		}
		return word
	})
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > maxDetailRunes {
		text = string(runes[:maxDetailRunes]) + "..."
	}
	return text
}

// looksRandom reports whether a long word could be a token. Words such as
// device_validation_required are kept.
func looksRandom(word string) bool {
	hasDigit := strings.ContainsAny(word, "0123456789")
	mixedCase := strings.ToLower(word) != word && strings.ToUpper(word) != word
	return hasDigit || (len(word) >= 20 && mixedCase) || len(word) >= 48
}
