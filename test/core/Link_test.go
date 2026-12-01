package core_test

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"

	"tg-downloader/src/core"
)

var trackingKeys = []string{
	"utm_source",
	"utm_medium",
	"utm_campaign",
	"utm_term",
	"utm_content",
	"fbclid",
	"igsh",
	"igshid",
	"si",
	"feature",
}

type normalizeLinkCase struct {
	name     string
	input    string
	expected string
}

func normalizeLinkCases() []normalizeLinkCase {
	tests := []normalizeLinkCase{
		{"trims whitespace", "  https://x.com/a  ", "https://x.com/a"},
		{"lowers scheme and host keeps path case", "HTTPS://X.com/A", "https://x.com/A"},
		{"removes fragment", "https://x.com/a#section", "https://x.com/a"},
		{"removes trailing slash", "https://x.com/a/", "https://x.com/a"},
		{"keeps root slash", "https://x.com/", "https://x.com/"},
		{"removes trailing slash with query", "https://x.com/a/?b=1", "https://x.com/a?b=1"},
		{"keeps encoded slash in path", "https://x.com/a%2Fb/", "https://x.com/a%2Fb"},
		{"sorts remaining query", "https://x.com/a?z=1&a=2", "https://x.com/a?a=2&z=1"},
		{
			"removes tracking and keeps video id",
			"https://www.youtube.com/watch?v=abc123&utm_source=x&si=y",
			"https://www.youtube.com/watch?v=abc123",
		},
		{"parse error unclosed bracket returns trimmed input", "  http://[::1  ", "http://[::1"},
		{"parse error bad escape returns trimmed input", "  %zz  ", "%zz"},
	}

	for _, key := range trackingKeys {
		tests = append(tests,
			normalizeLinkCase{
				"removes tracking key " + key,
				"https://x.com/a?" + key + "=1",
				"https://x.com/a",
			},
			normalizeLinkCase{
				"removes tracking key " + key + " and keeps other params",
				"https://x.com/a?b=1&" + key + "=1",
				"https://x.com/a?b=1",
			},
		)
	}

	return tests
}

func TestNormalizeLink_Table(t *testing.T) {
	for _, tt := range normalizeLinkCases() {
		t.Run(tt.name, func(t *testing.T) {
			actual := core.NormalizeLink(tt.input)
			if actual != tt.expected {
				t.Fatalf("NormalizeLink(%q) = %q, expected %q", tt.input, actual, tt.expected)
			}
		})
	}
}

func TestNormalizeLink_EmptyQueryHasNoMark(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"bare question mark", "https://x.com/a?"},
		{"only tracking key", "https://x.com/a?utm_source=x"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := core.NormalizeLink(tt.input)
			if actual != "https://x.com/a" {
				t.Fatalf("NormalizeLink(%q) = %q, expected %q", tt.input, actual, "https://x.com/a")
			}
		})
	}
}

func TestNormalizeLink_Idempotent(t *testing.T) {
	for _, tt := range normalizeLinkCases() {
		t.Run(tt.name, func(t *testing.T) {
			once := core.NormalizeLink(tt.input)
			twice := core.NormalizeLink(once)
			if once != twice {
				t.Fatalf("not idempotent for %q: first %q, second %q", tt.input, once, twice)
			}
		})
	}
}

func TestInlineResultID_Format(t *testing.T) {
	hexPattern := regexp.MustCompile(`^[0-9a-f]{32}$`)
	prefixes := []string{core.InlineResultPlaceholderPrefix, core.InlineResultCachedPrefix, "dl:", "cm:"}

	for _, prefix := range prefixes {
		t.Run(prefix, func(t *testing.T) {
			result := core.InlineResultID(prefix, "https://example.com/a")
			if !strings.HasPrefix(result, prefix) {
				t.Fatalf("result %q has no prefix %q", result, prefix)
			}
			rest := strings.TrimPrefix(result, prefix)
			if !hexPattern.MatchString(rest) {
				t.Fatalf("remainder %q is not 32 lowercase hex characters", rest)
			}
			if len(result) > 64 {
				t.Fatalf("result length %d exceeds 64", len(result))
			}
		})
	}
}

func TestInlineResultID_PrefixesDiffer(t *testing.T) {
	link := "https://example.com/a"
	placeholder := core.InlineResultID("dl:", link)
	cached := core.InlineResultID("cm:", link)
	if placeholder == cached {
		t.Fatalf("expected different ids for different prefixes, got %q", placeholder)
	}
}

func TestInlineResultID_Deterministic(t *testing.T) {
	first := core.InlineResultID("dl:", "https://example.com/a")
	second := core.InlineResultID("dl:", "https://example.com/a")
	if first != second {
		t.Fatalf("expected equal ids, got %q and %q", first, second)
	}
}

func TestInlineResultID_Vector(t *testing.T) {
	link := "https://example.com/a"

	literal := core.InlineResultID("dl:", link)
	if literal != "dl:2dce0a4c50441bfccfa9caf4b58c3cba" {
		t.Fatalf("InlineResultID = %q, expected %q", literal, "dl:2dce0a4c50441bfccfa9caf4b58c3cba")
	}

	sum := sha256.Sum256([]byte(link))
	expected := "dl:" + hex.EncodeToString(sum[:])[:32]
	if literal != expected {
		t.Fatalf("InlineResultID = %q, expected sha256 prefix %q", literal, expected)
	}
}
