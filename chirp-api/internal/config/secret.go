package config

import (
	"fmt"
	"io"
)

const redacted = "[redacted]"

// Secret holds a sensitive string that is hidden when printed, logged or
// encoded. The zero value is an unset secret.
type Secret struct {
	// A pointer, because fmt ignores the methods of a Secret in an unexported
	// field and would print a plain string.
	value *string
}

// NewSecret wraps value. An empty value gives an unset secret.
func NewSecret(value string) Secret {
	if value == "" {
		return Secret{}
	}
	return Secret{value: &value}
}

// IsSet reports whether there is a value.
func (s Secret) IsSet() bool { return s.value != nil }

// Reveal returns the value. Call it only where the value is sent, and never
// pass the result to a log or an error.
func (s Secret) Reveal() string {
	if s.value == nil {
		return ""
	}
	return *s.value
}

// Format implements fmt.Formatter, which covers every formatting verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText implements encoding.TextMarshaler, which JSON and slog use.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
