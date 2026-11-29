package logger

import (
	"io"
	"regexp"
	"strings"
	"sync"
)

const redactedPlaceholder = "[REDACTED]"

var (
	// botURLTokenPattern matches the token as it appears in Telegram Bot API request URLs.
	botURLTokenPattern = regexp.MustCompile(`/bot[0-9]+:[A-Za-z0-9_-]+`)
	// botTokenPattern matches a bare Telegram bot token (format enforced by the config schema).
	botTokenPattern = regexp.MustCompile(`[0-9]{8,10}:[A-Za-z0-9_-]{35}`)
)

// RedactingWriter is an io.Writer that removes secrets from everything written
// through it before passing the data to the destination writer.
type RedactingWriter struct {
	mu      sync.Mutex
	dst     io.Writer
	secrets []string
}

// NewRedactingWriter creates a writer that redacts the given exact secrets and
// anything that looks like a Telegram bot token before writing to dst.
func NewRedactingWriter(dst io.Writer, secrets ...string) *RedactingWriter {
	w := &RedactingWriter{dst: dst}

	for _, secret := range secrets {
		w.AddSecret(secret)
	}

	return w
}

// AddSecret registers an additional exact secret to redact. Empty strings are ignored.
func (w *RedactingWriter) AddSecret(secret string) {
	if secret == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.secrets = append(w.secrets, secret)
}

// Write redacts p and writes the result to the destination. On success it
// returns len(p) of the original input, as required by the io.Writer contract.
func (w *RedactingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	redacted := RedactSecrets(string(p), w.secrets...)

	if _, err := w.dst.Write([]byte(redacted)); err != nil {
		return 0, err
	}

	return len(p), nil
}

// RedactSecrets replaces every exact secret and every Telegram bot token
// pattern in s with a placeholder.
func RedactSecrets(s string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}

		s = strings.ReplaceAll(s, secret, redactedPlaceholder)
	}

	s = botURLTokenPattern.ReplaceAllString(s, "/bot"+redactedPlaceholder)
	s = botTokenPattern.ReplaceAllString(s, redactedPlaceholder)

	return s
}
