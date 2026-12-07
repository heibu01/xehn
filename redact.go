package main

import (
	"net/url"
	"regexp"
	"strings"
)

// Subscription URLs carry the credential in the query string, and Go's
// http errors embed the full URL. Those errors end up in the GUI log, which
// users copy into bug reports, so any error that may contain a URL must be
// scrubbed before it is shown or logged.

var urlInText = regexp.MustCompile(`https?://[^\s"'<>]+`)

// credentialParam catches token=... fragments left behind when a malformed
// URL (e.g. a space in the host) stops the URL regex from matching the
// whole address.
var credentialParam = regexp.MustCompile(`(?i)\b(token|password|passwd|secret|api[_-]?key|access[_-]?token)=[^\s&"']+`)

// redactURL keeps scheme, host and path for debugging, and drops userinfo,
// query and fragment, where tokens live.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[redacted-url]"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	out := u.String()
	if strings.Contains(raw, "?") {
		out += "?[redacted]"
	}
	return out
}

// scrubURLs replaces every URL in a message with its redacted form.
func scrubURLs(msg string) string {
	msg = credentialParam.ReplaceAllString(msg, "$1=[redacted]")
	return urlInText.ReplaceAllStringFunc(msg, func(m string) string {
		// Trailing punctuation is usually sentence punctuation, not URL.
		trimmed := strings.TrimRight(m, ".,;:)")
		return redactURL(trimmed) + m[len(trimmed):]
	})
}
