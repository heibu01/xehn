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
