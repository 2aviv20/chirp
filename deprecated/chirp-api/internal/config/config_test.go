package config

import (
	"strings"
	"testing"
)

const dummyKey = "dummy-key-for-tests"

func load(env map[string]string) (Config, error) {
	return Load(func(name string) string { return env[name] })
}

func TestDefaultsNeedNoKey(t *testing.T) {
	cfg, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != defaultPort || cfg.MockURL != defaultMockURL || cfg.Provider != ProviderMock ||
		cfg.TesterKey.IsSet() || cfg.Proxy.IsSet() {
		t.Errorf("got %+v, key set: %t", cfg, cfg.TesterKey.IsSet())
	}
}

func TestReadsEveryVariable(t *testing.T) {
	cfg, err := load(map[string]string{
		"CHIRP_PORT": "9000", "CHIRP_MOCK_URL": "http://127.0.0.1:9001", "TESTER_KEY": dummyKey,
		"CHIRP_PROVIDER": "upstream", "CHIRP_PROXY": "proxy.test:1:user:" + dummyKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9000 || cfg.MockURL != "http://127.0.0.1:9001" || cfg.Provider != ProviderUpstream {
		t.Errorf("got %+v", cfg)
	}
	if !cfg.TesterKey.IsSet() || cfg.TesterKey.Reveal() != dummyKey {
		t.Error("the tester key was not read")
	}
	if cfg.Proxy.Reveal() != "proxy.test:1:user:"+dummyKey {
		t.Error("the proxy was not read")
	}
}

func TestProviderValidation(t *testing.T) {
	if _, err := load(map[string]string{"CHIRP_PROVIDER": "live"}); err == nil {
		t.Error("an unknown provider was accepted")
	}
	_, err := load(map[string]string{"CHIRP_PROVIDER": "upstream"})
	if err == nil || !strings.Contains(err.Error(), "TESTER_KEY is required") {
		t.Errorf("upstream without a key: err = %v", err)
	}
}

func TestPort(t *testing.T) {
	for value, want := range map[string]int{"": defaultPort, "0": 0, "65535": 65535} {
		if cfg, err := load(map[string]string{"CHIRP_PORT": value}); err != nil || cfg.Port != want {
			t.Errorf("%q: got %d, %v", value, cfg.Port, err)
		}
	}
	for _, value := range []string{"abc", "-1", "65536", "80.5"} {
		if _, err := load(map[string]string{"CHIRP_PORT": value}); err == nil {
			t.Errorf("%q: expected an error", value)
		}
	}
}

func TestInvalidSecretsAreRejectedWithoutShowingThem(t *testing.T) {
	for _, name := range []string{"TESTER_KEY", "CHIRP_PROXY"} {
		testInvalidSecret(t, name)
	}
}

func testInvalidSecret(t *testing.T, name string) {
	for _, value := range []string{
		" ", " " + dummyKey, dummyKey + "\n", "dummy key", dummyKey + "\x00", dummyKey + "\x7f", dummyKey + "é",
	} {
		cfg, err := load(map[string]string{name: value})
		if err == nil {
			t.Errorf("%q: expected an error", value)
			continue
		}
		if !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "dummy") {
			t.Errorf("unhelpful or leaking error: %v", err)
		}
		if cfg.TesterKey.IsSet() || cfg.Proxy.IsSet() {
			t.Errorf("%q: a rejected secret was returned", value)
		}
	}
}
