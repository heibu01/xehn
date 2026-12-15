package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRedactURLDropsToken(t *testing.T) {
	got := redactURL("https://user:pass@sub.example.com/api/v1/client/subscribe?token=SECRET123&flag=clash#frag")
	if strings.Contains(got, "SECRET123") || strings.Contains(got, "pass") {
		t.Fatalf("redacted URL still leaks credentials: %s", got)
	}
	if !strings.HasPrefix(got, "https://sub.example.com/api/v1/client/subscribe") {
		t.Fatalf("redacted URL lost debugging context: %s", got)
	}
}

func TestScrubURLsInErrorText(t *testing.T) {
	msg := `Get "https://sub.example.com/sub?token=SECRET123": dial tcp: i/o timeout`
	got := scrubURLs(msg)
	if strings.Contains(got, "SECRET123") {
		t.Fatalf("scrubbed message still leaks token: %s", got)
	}
	if !strings.Contains(got, "sub.example.com") || !strings.Contains(got, "i/o timeout") {
		t.Fatalf("scrubbed message lost context: %s", got)
	}
}

func TestFetchSubscriptionBadURLDoesNotLeakToken(t *testing.T) {
	_, err := FetchSubscription(context.Background(), "https://exa mple.com/sub?token=SECRET123", time.Second)
	if err == nil {
		t.Fatal("expected parse error")
	}
	if strings.Contains(err.Error(), "SECRET123") {
		t.Fatalf("error leaks subscription token: %v", err)
	}
}

func TestScrubForLogRedactsCredentials(t *testing.T) {
	cases := []struct {
		name string
		in   string
		leak string // substring that must NOT survive
		keep string // substring that MUST survive for debugging
	}{
		{
			name: "url query token",
			in:   `core: GET https://sub.example.com/api/v1/client/subscribe?token=SECRET123&flag=clash 200 OK`,
			leak: "SECRET123",
			keep: "sub.example.com/api/v1/client/subscribe",
		},
		{
			name: "bare password fragment",
			in:   `auth: failed password=hunter2 for user admin`,
			leak: "hunter2",
			keep: "auth: failed",
		},
		{
			name: "userinfo in url",
			in:   `proxy dial https://user:passw0rd@10.0.0.1:8443 timed out`,
			leak: "passw0rd",
			keep: "10.0.0.1:8443",
		},
		{
			name: "plain text untouched",
			in:   "connect: handshake ok, latency 42ms",
			leak: "",
			keep: "latency 42ms",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := scrubForLog(c.in)
			if c.leak != "" && strings.Contains(got, c.leak) {
				t.Fatalf("scrubForLog leaked %q: %s", c.leak, got)
			}
			if !strings.Contains(got, c.keep) {
				t.Fatalf("scrubForLog dropped debugging context %q: %s", c.keep, got)
			}
		})
	}
}

func TestScrubForLogIsIdempotent(t *testing.T) {
	in := `Get "https://sub.example.com/sub?token=SECRET123": i/o timeout`
	once := scrubForLog(in)
	twice := scrubForLog(once)
	if once != twice {
		t.Fatalf("scrubForLog not idempotent:\n once=%s\ntwice=%s", once, twice)
	}
	if strings.Contains(twice, "SECRET123") {
		t.Fatalf("token leaked after double scrub: %s", twice)
	}
}
