// Package config reads the settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
)

// Values of CHIRP_PROVIDER.
const (
	ProviderMock     = "mock"
	ProviderUpstream = "upstream"
)

const (
	defaultPort    = 8080
	defaultMockURL = "http://127.0.0.1:8081"
)

// Config holds the validated settings.
type Config struct {
	Port     int
	Provider string // ProviderMock or ProviderUpstream
	MockURL  string // only used by ProviderMock
	// The secrets are only used by ProviderUpstream, which requires the key.
	TesterKey Secret
	Proxy     Secret
}

// Load reads the settings through getenv, which is os.Getenv outside tests. An
// unset variable and an empty one are treated the same.
func Load(getenv func(string) string) (Config, error) {
	port, err := parsePort(getenv("CHIRP_PORT"))
	if err != nil {
		return Config{}, err
	}
	provider := getenv("CHIRP_PROVIDER")
	if provider == "" {
		provider = ProviderMock
	}
	if provider != ProviderMock && provider != ProviderUpstream {
		return Config{}, errors.New("CHIRP_PROVIDER must be mock or upstream")
	}
	key, err := parseSecret("TESTER_KEY", getenv)
	if err != nil {
		return Config{}, err
	}
	if provider == ProviderUpstream && !key.IsSet() {
		return Config{}, errors.New("TESTER_KEY is required when CHIRP_PROVIDER is upstream")
	}
	proxy, err := parseSecret("CHIRP_PROXY", getenv)
	if err != nil {
		return Config{}, err
	}
	mockURL := getenv("CHIRP_MOCK_URL")
	if mockURL == "" {
		mockURL = defaultMockURL
	}
	return Config{Port: port, Provider: provider, MockURL: mockURL, TesterKey: key, Proxy: proxy}, nil
}

// parsePort accepts 0, which picks a free port.
func parsePort(value string) (int, error) {
	if value == "" {
		return defaultPort, nil
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 0 || port > 65535 {
		return 0, fmt.Errorf("CHIRP_PORT must be a number from 0 to 65535, got %q", value)
	}
	return port, nil
}

// parseSecret rejects characters that point to a copying mistake and could not
// be sent in an HTTP header. The error must never contain the value.
func parseSecret(name string, getenv func(string) string) (Secret, error) {
	value := getenv(name)
	for _, c := range []byte(value) {
		if c <= ' ' || c > '~' {
			return Secret{}, fmt.Errorf("%s must not contain spaces, line breaks or non-ASCII characters", name)
		}
	}
	return NewSecret(value), nil
}
