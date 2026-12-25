package mockserver

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Mode selects what kind of response the server simulates.
type Mode string

const (
	ModeNormal    Mode = "normal"    // the fixture, unchanged
	ModeEmpty     Mode = "empty"     // a zero-length body
	ModeMalformed Mode = "malformed" // the fixture, truncated into invalid JSON
	ModeTimeout   Mode = "timeout"   // no response, then a dropped connection
	ModeError     Mode = "error"     // a 5xx status with a JSON error body
)

// MaxDelay is the longest accepted response delay.
const MaxDelay = time.Minute

// Query parameters that override the server's default Scenario per request.
const (
	paramPrefix = "mock_"
	paramMode   = "mock_mode"
	paramStatus = "mock_status"
	paramDelay  = "mock_delay"
)

// Scenario describes how to respond. The zero value serves fixtures normally.
type Scenario struct {
	Mode   Mode          // empty means ModeNormal
	Status int           // 0 means 500 for ModeError and 200 otherwise
	Delay  time.Duration // wait before responding
}

// resolve validates s and fills in its defaults.
func (s Scenario) resolve() (Scenario, error) {
	switch s.Mode {
	case "":
		s.Mode = ModeNormal
	case ModeNormal, ModeEmpty, ModeMalformed, ModeTimeout, ModeError:
	default:
		return s, errors.New("mode must be normal, empty, malformed, timeout or error")
	}
	if s.Status == 0 {
		s.Status = http.StatusOK
		if s.Mode == ModeError {
			s.Status = http.StatusInternalServerError
		}
	}
	// 1xx is excluded because informational responses are not final.
	if s.Status < 200 || s.Status > 599 {
		return s, errors.New("status must be between 200 and 599")
	}
	if s.Mode == ModeError && s.Status < 500 {
		return s, errors.New("error mode needs a 5xx status")
	}
	if s.Mode == ModeMalformed && !allowsBody(s.Status) {
		return s, errors.New("malformed mode needs a status that allows a body, not 204 or 304")
	}
	if s.Delay < 0 || s.Delay > MaxDelay {
		return s, fmt.Errorf("delay must be between 0 and %s", MaxDelay)
	}
	return s, nil
}

// withOverrides returns s with any mock_* query parameters applied. Messages
// do not echo the submitted values.
func (s Scenario) withOverrides(query url.Values) (Scenario, error) {
	for name, values := range query {
		if !strings.HasPrefix(name, paramPrefix) {
			continue
		}
		value := values[0]
		switch name {
		case paramMode:
			s.Mode = Mode(value)
		case paramStatus:
			status, err := strconv.Atoi(value)
			if err != nil {
				return s, errors.New("mock_status must be an integer")
			}
			s.Status = status
		case paramDelay:
			delay, err := time.ParseDuration(value)
			if err != nil {
				return s, errors.New("mock_delay must be a duration such as 250ms")
			}
			s.Delay = delay
		default:
			return s, errors.New("unknown mock_ parameter; use mock_mode, mock_status or mock_delay")
		}
	}
	return s, nil
}
