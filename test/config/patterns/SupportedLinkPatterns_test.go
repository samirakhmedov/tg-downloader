package patterns_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"tg-downloader/src/core"
)

var entryRegex = regexp.MustCompile(`(?m)^\s*name = "([^"]+)"\s*\n\s*pattern = "(.*)"\s*$`)

func repoRoot(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test file path")
	}

	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}

	return string(data)
}

// extractPatterns returns entry name to regex pattern for every consecutive
// `name = "..."` and `pattern = "..."` line pair, with Pkl string escapes
// (doubled backslashes) converted to the real regex text.
func extractPatterns(content string) map[string]string {
	result := make(map[string]string)

	for _, m := range entryRegex.FindAllStringSubmatch(content, -1) {
		result[m[1]] = strings.ReplaceAll(m[2], "\\\\", "\\")
	}

	return result
}

// installHeredoc returns the Config.pkl text embedded in install.sh.
func installHeredoc(t *testing.T, script string) string {
	t.Helper()

	const startMarker = "<< 'PKLEOF'"

	start := strings.Index(script, startMarker)
	if start < 0 {
		t.Fatal("PKLEOF heredoc start not found in install.sh")
	}

	body := script[start+len(startMarker):]

	end := strings.Index(body, "\nPKLEOF")
	if end < 0 {
		t.Fatal("PKLEOF heredoc end not found in install.sh")
	}

	return body[:end]
}

func loadAllCopies(t *testing.T) map[string]map[string]string {
	t.Helper()

	return map[string]map[string]string{
		"config/Example.pkl":         extractPatterns(readRepoFile(t, "config/Example.pkl")),
		"config/InstallTemplate.pkl": extractPatterns(readRepoFile(t, "config/InstallTemplate.pkl")),
		"install.sh":                 extractPatterns(installHeredoc(t, readRepoFile(t, "install.sh"))),
	}
}

// diffPatterns lists every difference between two name-to-pattern maps.
func diffPatterns(left, right map[string]string) []string {
	var diffs []string

	for name, lp := range left {
		rp, ok := right[name]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("%q missing on the right", name))
			continue
		}

		if lp != rp {
			diffs = append(diffs, fmt.Sprintf("%q differs: %s != %s", name, lp, rp))
		}
	}

	for name := range right {
		if _, ok := left[name]; !ok {
			diffs = append(diffs, fmt.Sprintf("%q missing on the left", name))
		}
	}

	sort.Strings(diffs)

	return diffs
}

func patternFor(t *testing.T, name string) *regexp.Regexp {
	t.Helper()

	pattern, ok := loadAllCopies(t)["config/Example.pkl"][name]
	if !ok {
		t.Fatalf("entry %q not found in config/Example.pkl", name)
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("compile %q: %v", name, err)
	}

	return re
}

type urlCase struct {
	url   string
	match bool
}

func runCases(t *testing.T, entry string, cases []urlCase) {
	t.Helper()

	urlRe := regexp.MustCompile(core.URLRegexPattern)
	re := patternFor(t, entry)

	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			got := urlRe.MatchString(tc.url) && re.MatchString(tc.url)
			if got != tc.match {
				t.Errorf("%s: %q match = %v, want %v", entry, tc.url, got, tc.match)
			}
		})
	}
}

func positives(urls ...string) []urlCase {
	cases := make([]urlCase, 0, len(urls))
	for _, u := range urls {
		cases = append(cases, urlCase{url: u, match: true})
	}

	return cases
}

func negatives(urls ...string) []urlCase {
	cases := make([]urlCase, 0, len(urls))
	for _, u := range urls {
		cases = append(cases, urlCase{url: u, match: false})
	}

	return cases
}

func TestPatternsIdenticalAcrossCopies(t *testing.T) {
	copies := loadAllCopies(t)
	base := copies["config/Example.pkl"]

	for file, patterns := range copies {
		if diffs := diffPatterns(base, patterns); len(diffs) > 0 {
			t.Errorf("%s differs from config/Example.pkl: %s", file, strings.Join(diffs, "; "))
		}

		for _, required := range []string{"Pinterest", "YouTube"} {
			if _, ok := patterns[required]; !ok {
				t.Errorf("%s: entry %q not found", file, required)
			}
		}

		if _, ok := patterns["YouTube Shorts"]; ok {
			t.Errorf("%s: obsolete entry %q still present", file, "YouTube Shorts")
		}

		for name, pattern := range patterns {
			if _, err := regexp.Compile(pattern); err != nil {
				t.Errorf("%s: entry %q: pattern does not compile: %v", file, name, err)
			}
		}
	}
}

func TestPatternDriftDetected(t *testing.T) {
	const template = "name = \"Sample\"\npattern = \"^https://example\\\\.com/%s$\"\n"

	left := extractPatterns(fmt.Sprintf(template, "a+"))
	right := extractPatterns(fmt.Sprintf(template, "b+"))

	if len(left) != 1 || len(right) != 1 {
		t.Fatalf("expected one entry per snippet, got %d and %d", len(left), len(right))
	}

	if left["Sample"] != `^https://example\.com/a+$` {
		t.Fatalf("escape conversion failed: %q", left["Sample"])
	}

	if diffs := diffPatterns(left, right); len(diffs) == 0 {
		t.Error("drift between differing patterns was not reported")
	}

	if diffs := diffPatterns(left, left); len(diffs) != 0 {
		t.Errorf("identical patterns reported as different: %v", diffs)
	}
}

func TestPinterestPattern(t *testing.T) {
	cases := append(
		positives(
			"https://pin.it/AbCd123Ef",
			"https://pin.it/Zz9Yy8Xx7",
			"https://pin.it/Q1w2E3r4T",
			"https://pin.it/Q1w2E3r4T/",
			"https://pin.it/abc123?x=1",
			"https://www.pinterest.com/pin/123456789/",
			"https://ru.pinterest.com/pin/123456789/",
			"https://de.pinterest.com/pin/123456789/",
			"https://pinterest.co.uk/pin/123456789/?utm_source=x",
			"https://pinterest.com.au/pin/some-slug--123456789/",
			"https://pinterest.de/pin/1/",
		),
		negatives(
			"https://pin.it/",
			"https://www.pinterest.com/user/board/",
			"https://www.pinterest.com/pin/abc/",
			"https://evilpinterest.com/pin/123/",
			"https://pin.it.evil.com/abc",
			"http://pin.it/abc",
		)...,
	)

	runCases(t, "Pinterest", cases)
}

func TestYouTubePattern(t *testing.T) {
	cases := append(
		positives(
			"https://www.youtube.com/shorts/aaaaaaaaaaa",
			"https://youtube.com/shorts/aaaaaaaaaaa?si=xyz",
			"https://m.youtube.com/shorts/aaaaaaaaaaa/",
			"https://www.youtube.com/watch?v=aaaaaaaaaaa",
			"https://www.youtube.com/watch?v=aaaaaaaaaaa&t=10s",
			"https://www.youtube.com/watch?feature=share&v=aaaaaaaaaaa",
			"https://music.youtube.com/watch?v=aaaaaaaaaaa",
			"https://youtu.be/aaaaaaaaaaa",
			"https://youtu.be/aaaaaaaaaaa?si=xyz",
		),
		negatives(
			"https://www.youtube.com/channel/UCxxxx",
			"https://www.youtube.com/playlist?list=PLabc",
			"https://www.youtube.com/watch?v=short",
			"https://youtu.be/short",
			"https://evilyoutube.com/watch?v=aaaaaaaaaaa",
			"https://youtube.com.evil.com/watch?v=aaaaaaaaaaa",
			"http://www.youtube.com/watch?v=aaaaaaaaaaa",
		)...,
	)

	runCases(t, "YouTube", cases)
}

func TestOwnerLinkShapes(t *testing.T) {
	t.Run("Twitter/X", func(t *testing.T) {
		runCases(t, "Twitter/X", append(
			positives(
				"https://x.com/someuser/status/1234567890123456789",
				"https://x.com/someuser/status/1234567890123456789?a=1&s=19",
				"https://x.com/someuser/status/1234567890123456789/video/1",
				"https://x.com/someuser/status/1234567890123456789/video/2?a=1&s=19",
				"https://x.com/someuser/status/1234567890123456789/photo/1",
				"https://twitter.com/someuser/status/1234567890123456789",
				"https://www.vxtwitter.com/someuser/status/1234567890123456789",
			),
			negatives(
				"https://x.com/someuser/status/abc",
				"https://x.com/someuser/status/1234567890123456789/video/",
				"https://x.com/someuser/status/1234567890123456789/other/1",
				"https://evilx.com/someuser/status/1234567890123456789",
				"http://x.com/someuser/status/1234567890123456789",
			)...,
		))
	})

	t.Run("TikTok", func(t *testing.T) {
		runCases(t, "TikTok", positives(
			"https://vt.tiktok.com/ZSabc12345/",
			"https://vt.tiktok.com/ZSabc12345",
			"https://www.vt.tiktok.com/ZSabc12345/?x=1",
		))
	})

	t.Run("YouTube shorts without www", func(t *testing.T) {
		runCases(t, "YouTube", positives(
			"https://youtube.com/shorts/aaaaaaaaaaa?si=AbCdEf_123-x",
		))
	})

	t.Run("Instagram", func(t *testing.T) {
		runCases(t, "Instagram", append(
			positives(
				"https://www.instagram.com/p/AbCdEfGhIjK/?utm_source=synthetic_share",
				"https://www.instagram.com/p/AbCdEfGhIjK/?gwpx=dGVzdA==",
				"https://www.instagram.com/reel/AbCdEfGhIjK/?cnvx=YWJjZA==&knvt=1&avpt=2&evlk=3",
				"https://www.instagram.com/reel/AbCdEfGhIjK/",
			),
			negatives(
				"https://www.instagram.com/stories/user/123/",
				"https://www.instagram.com/user/",
			)...,
		))
	})
}
