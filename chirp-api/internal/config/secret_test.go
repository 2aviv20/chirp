package config

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestSecretNeverAppearsInOutput(t *testing.T) {
	secret := NewSecret(dummyKey)
	cfg := Config{TesterKey: secret}
	hidden := struct{ key Secret }{secret} // fmt cannot call methods here

	outputs := map[string]string{"error": fmt.Errorf("wrapped: %w", errors.New(fmt.Sprint(secret))).Error()}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%t", "%p"} {
		for name, value := range map[string]any{
			"secret": secret, "pointer": &secret, "config": cfg, "config pointer": &cfg,
			"slice": []Secret{secret}, "unexported field": hidden,
		} {
			outputs[name+" "+verb] = fmt.Sprintf(verb, value)
		}
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs["json"] = string(encoded)
	var text, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&text, nil)).Info("m", "key", secret, "config", cfg)
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("m", "key", secret, "config", cfg)
	outputs["text log"], outputs["json log"] = text.String(), jsonLog.String()

	for name, output := range outputs {
		if strings.Contains(output, dummyKey) || strings.Contains(strings.ToLower(output), hex.EncodeToString([]byte(dummyKey))) {
			t.Errorf("%s shows the secret: %s", name, output)
		}
	}
	for _, name := range []string{"secret %v", "config %+v", "json", "text log", "json log"} {
		if !strings.Contains(outputs[name], redacted) {
			t.Errorf("%s = %s, want %s in it", name, outputs[name], redacted)
		}
	}
}

func TestUnsetSecret(t *testing.T) {
	for _, secret := range []Secret{{}, NewSecret("")} {
		if secret.IsSet() || secret.Reveal() != "" {
			t.Error("an empty secret counts as set")
		}
	}
}
