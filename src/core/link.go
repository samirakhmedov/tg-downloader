package core

import (
	"net/url"
	"strings"
)

var trackingQueryKeys = []string{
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

func NormalizeLink(raw string) string {
	trimmed := strings.TrimSpace(raw)

	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}

	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""

	if len(u.Path) > 1 {
		u.Path = strings.TrimSuffix(u.Path, "/")
		u.RawPath = strings.TrimSuffix(u.RawPath, "/")
	}

	q := u.Query()
	for _, key := range trackingQueryKeys {
		delete(q, key)
	}
	u.RawQuery = q.Encode()
	u.ForceQuery = false

	return u.String()
}
