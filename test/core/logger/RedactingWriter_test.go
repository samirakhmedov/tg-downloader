package logger_test

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/src/core/logger"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

var fakeToken = "123456789:" + strings.Repeat("A", 35)

func TestRedactSecrets(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		secrets []string
		want    string
	}{
		{
			name:  "url form line",
			input: `Post "https://api.telegram.org/bot` + fakeToken + `/getUpdates": dial tcp 1.2.3.4:443: i/o timeout`,
			want:  `Post "https://api.telegram.org/bot[REDACTED]/getUpdates": dial tcp 1.2.3.4:443: i/o timeout`,
		},
		{
			name:  "bare token",
			input: "token is " + fakeToken + " here",
			want:  "token is [REDACTED] here",
		},
		{
			name:    "exact secret of non standard format",
			input:   "key abc:short leaked",
			secrets: []string{"abc:short"},
			want:    "key [REDACTED] leaked",
		},
		{
			name:  "two occurrences in one line",
			input: "a " + fakeToken + " b /bot" + fakeToken + "/getMe",
			want:  "a [REDACTED] b /bot[REDACTED]/getMe",
		},
		{
			name:  "unrelated text unchanged",
			input: "Failed to get updates, retrying in 3 seconds...",
			want:  "Failed to get updates, retrying in 3 seconds...",
		},
		{
			name:    "empty secret ignored",
			input:   "nothing to hide here",
			secrets: []string{""},
			want:    "nothing to hide here",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logger.RedactSecrets(tt.input, tt.secrets...); got != tt.want {
				t.Errorf("RedactSecrets() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRedactingWriterWrite(t *testing.T) {
	var dst bytes.Buffer
	w := logger.NewRedactingWriter(&dst, "abc:short")

	input := []byte("line /bot" + fakeToken + "/getUpdates and abc:short\n")

	n, err := w.Write(input)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if n != len(input) {
		t.Errorf("Write() returned %d, want original length %d", n, len(input))
	}

	want := "line /bot[REDACTED]/getUpdates and [REDACTED]\n"
	if dst.String() != want {
		t.Errorf("destination = %q, want %q", dst.String(), want)
	}
}

func TestRedactingWriterAddSecret(t *testing.T) {
	var dst bytes.Buffer
	w := logger.NewRedactingWriter(&dst)

	w.AddSecret("")
	w.AddSecret("late-secret")

	if _, err := w.Write([]byte("value late-secret end")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if want := "value [REDACTED] end"; dst.String() != want {
		t.Errorf("destination = %q, want %q", dst.String(), want)
	}
}

func TestRedactingWriterEmptySecretKeepsText(t *testing.T) {
	var dst bytes.Buffer
	w := logger.NewRedactingWriter(&dst, "")

	if _, err := w.Write([]byte("plain text")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if dst.String() != "plain text" {
		t.Errorf("destination = %q, want unchanged text", dst.String())
	}
}

// syncBuffer is a bytes.Buffer safe for use by the polling goroutine and the test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// fakeClient answers getMe successfully and fails getUpdates with a *url.Error,
// the same error shape that leaks the token in production.
type fakeClient struct{}

func (fakeClient) Do(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/getMe") {
		body := `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"t","username":"t"}}`

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	}

	return nil, &url.Error{Op: "Post", URL: req.URL.String(), Err: errors.New("connection reset by peer")}
}

func TestBotAPILoggerRedactsToken(t *testing.T) {
	buf := &syncBuffer{}

	bot, err := tgbotapi.NewBotAPIWithClient(fakeToken, tgbotapi.APIEndpoint, fakeClient{})
	if err != nil {
		t.Fatalf("NewBotAPIWithClient() error = %v", err)
	}

	if err := tgbotapi.SetLogger(log.New(logger.NewRedactingWriter(buf, fakeToken), "", 0)); err != nil {
		t.Fatalf("SetLogger() error = %v", err)
	}

	bot.GetUpdatesChan(tgbotapi.NewUpdate(0))

	deadline := time.Now().Add(6 * time.Second)
	for buf.String() == "" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}

	bot.StopReceivingUpdates()

	got := buf.String()

	if got == "" {
		t.Fatal("no log output captured from the bot library")
	}

	if !strings.Contains(got, "/bot[REDACTED]/getUpdates") {
		t.Errorf("captured log does not contain redacted URL: %q", got)
	}

	if strings.Contains(got, fakeToken) {
		t.Errorf("captured log leaks the token: %q", got)
	}
}
