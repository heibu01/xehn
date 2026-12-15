package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// forwardProxy is a minimal loopback HTTP forward proxy: it accepts an
// absolute-form request, dials the origin itself and relays the bytes. It is
// used to prove a subscription fetch is actually routed through the mixed port
// rather than dialing the target directly.
type forwardProxy struct {
	ln       net.Listener
	requests int
}

func startForwardProxy(t *testing.T) *forwardProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &forwardProxy{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.handle(c)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return p
}

func (p *forwardProxy) handle(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	p.requests++
	upstream, err := net.DialTimeout("tcp", req.URL.Host, 5*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	// Rewrite the request line to origin-form for the origin server. Host lives
	// in req.Host, not req.Header, so emit it explicitly or the origin 400s.
	if req.Host != "" && req.Header.Get("Host") == "" {
		req.Header.Set("Host", req.Host)
	}
	fmt.Fprintf(upstream, "%s %s %s\r\n", req.Method, req.URL.RequestURI(), req.Proto)
	_ = req.Header.Write(upstream)
	_, _ = io.WriteString(upstream, "\r\n")
	done := make(chan struct{})
	go func() { _, _ = io.Copy(upstream, br); close(done) }()
	_, _ = io.Copy(c, upstream)
	<-done
}

func (p *forwardProxy) addr() string { return p.ln.Addr().String() }

// The loopback proxy hop must be allowed: before the fix the SSRF blocklist in
// DialContext rejected 127.0.0.1, so a fetch with a live tunnel could never
// reach the mixed port and "connect first, then refresh" silently broke.
func TestSubTransportRoutesThroughLoopbackProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "from-target")
	}))
	defer target.Close()

	proxy := startForwardProxy(t)
	client := &http.Client{
		Transport: subTransport(proxy.addr(), 5*time.Second),
		Timeout:   5 * time.Second,
	}
	resp, err := client.Get(target.URL)
	if err != nil {
		t.Fatalf("proxied fetch failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "from-target" {
		t.Fatalf("got body %q, want %q", body, "from-target")
	}
	if proxy.requests == 0 {
		t.Fatal("forward proxy saw no request: the fetch did not ride the tunnel")
	}
}

// Allowing the loopback proxy hop must not weaken target filtering: a direct
// (no-tunnel) fetch to a loopback target is still rejected, preserving the SSRF
// defense for untrusted subscription URLs.
func TestSubTransportDirectStillBlocksLoopback(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("loopback target was reached by a direct fetch")
	}))
	defer target.Close()

	client := &http.Client{
		Transport: subTransport("", 5*time.Second),
		Timeout:   5 * time.Second,
	}
	if _, err := client.Get(target.URL); err == nil {
		t.Fatal("direct loopback fetch was not blocked")
	}
}

// Fail-closed: when a tunnel is configured but its port is not actually
// listening (core crashed mid-session, reconnect in progress), the fetch must
// error instead of bypassing the proxy and dialing the target over the physical
// network, which would leak the subscription token.
func TestSubTransportProxyUnreachableFailsClosed(t *testing.T) {
	port, err := freeTCPPort()
	if err != nil {
		t.Fatal(err)
	}
	proxyHost := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached = true
	}))
	defer target.Close()

	client := &http.Client{
		Transport: subTransport(proxyHost, 2*time.Second),
		Timeout:   5 * time.Second,
	}
	if _, err := client.Get(target.URL); err == nil {
		t.Fatal("fetch succeeded despite an unreachable proxy")
	}
	if reached {
		t.Fatal("target was dialed directly: proxy bypass leaked the request")
	}
}

// subProxyAddr reads state.json: any connected session with a mixed port routes
// through the tunnel; anything else stays direct.
func TestSubProxyAddrFromState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WARP_CLIENT_HOME", dir)

	cases := []struct {
		name string
		st   clientState
		want string
		ok   bool
	}{
		{"connected subscription session", clientState{Connected: true, MixedPort: 7890, SubMode: true}, "127.0.0.1:7890", true},
		{"connected warp session routes too", clientState{Connected: true, MixedPort: 7890}, "127.0.0.1:7890", true},
		{"disconnected stays direct", clientState{Connected: false, MixedPort: 7890}, "", false},
		{"connected without port stays direct", clientState{Connected: true, MixedPort: 0}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := saveState(tc.st); err != nil {
				t.Fatalf("saveState: %v", err)
			}
			got, ok := subProxyAddr()
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got %q,%v; want %q,%v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
