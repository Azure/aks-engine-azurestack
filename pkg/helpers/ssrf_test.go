// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package helpers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestIsDangerousHostname(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"example.com":              false,
		"example.com.":             false,
		"vault.azure.net":          false,
		"0storage.blob.contoso.co": false,
		"8.8.8.8":                  false,
		"[2001:4860:4860::8888]":   false,
		"":                         true,
		"LocalHost":                true,
		"localhost.":               true,
		"foo.localhost":            true,
		"metadata.google.internal": true,
		"127.0.1.1":                true,
		"169.254.169.254":          true,
		"169.254.169.254.":         true,
		"168.63.129.16":            true,
		"0.0.0.0":                  true,
		"10.0.0.1":                 true,
		"172.16.0.1":               true,
		"192.168.1.1":              true,
		"100.64.0.1":               true,
		"255.255.255.255":          true,
		"224.0.0.1":                true,
		// notations that some resolvers accept
		"127.1":            true,
		"2130706433":       true,
		"0x7f000001":       true,
		"0177.0.0.1":       true,
		"169.254.0xa9.254": true,
		// full-width characters are mapped to ASCII by HTTP clients
		"\uff11\uff12\uff17.0.0.1": true,
		"localhos\uff54":           true,
		"::1":                      true,
		"[::1]":                    true,
		"[::]":                     true,
		"::1%1":                    true,
		"fe80::1":                  true,
		"fd00::1":                  true,
		"::ffff:169.254.169.254":   true,
		"64:ff9b::a9fe:a9fe":       true,
	}
	for hostname, dangerous := range tests {
		if IsDangerousHostname(hostname) != dangerous {
			t.Errorf("hostname %q: expected dangerous=%t", hostname, dangerous)
		}
	}
}

func TestContainsPathTraversal(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"/a/b.c/100%25":                       false,
		"/a/100%":                             false,
		"/a/../b":                             true,
		"/a/%2E%2e/b":                         true,
		"/a/.%252e/b":                         true,
		"/a/%zz/%2e%2e/b":                     true,
		strings.Repeat("%25", 1):              false,
		"%" + strings.Repeat("25", 20) + "2e": true,
	}
	for path, traversal := range tests {
		if ContainsPathTraversal(path) != traversal {
			t.Errorf("path %q: expected traversal=%t", path, traversal)
		}
	}
}

func TestRejectHostLocalAddress(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"20.1.2.3:443": true,
		// Azure Stack Hub endpoints usually resolve to private addresses
		"10.1.2.3:443":                 true,
		"192.168.102.2:443":            true,
		"100.64.1.2:443":               true,
		"[fd00::1]:443":                true,
		"127.0.0.1:443":                false,
		"169.254.169.254:80":           false,
		"168.63.129.16:80":             false,
		"0.0.0.0:443":                  false,
		"[::1]:443":                    false,
		"[fe80::1%eth0]:443":           false,
		"[::ffff:169.254.169.254]:443": false,
		"[64:ff9b::a9fe:a9fe]:443":     false,
	}
	for address, allowed := range tests {
		if err := rejectHostLocalAddress("tcp", address, nil); (err == nil) != allowed {
			t.Errorf("address %s: expected allowed=%t, got error: %v", address, allowed, err)
		}
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSSRFSafeTransportValidatesRedirects(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"https://cdn.contoso.com/file":             true,
		"http://169.254.169.254/metadata/instance": false,
		"https://169.254.169.254/":                 false,
		"https://user@cdn.contoso.com/":            false,
		"http://cdn.contoso.com/file":              false,
	}
	for location, allowed := range tests {
		var requested []string
		client := &http.Client{Transport: &ssrfSafeTransport{direct: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			requested = append(requested, req.URL.String())
			res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: req}
			if len(requested) == 1 {
				res.StatusCode = http.StatusFound
				res.Header.Set("Location", location)
			}
			return res, nil
		})}}
		res, err := client.Get("https://extensions.contoso.com/")
		if err == nil {
			res.Body.Close()
		}
		if (err == nil) != allowed || (len(requested) == 2) != allowed {
			t.Errorf("redirect to %s: expected allowed=%t, got error: %v, requests: %v", location, allowed, err, requested)
		}
	}
}

func TestSSRFSafeHTTPClientConnections(t *testing.T) {
	t.Parallel()
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusTeapot)
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	transport, ok := NewSSRFSafeHTTPClient(5 * time.Second).Transport.(*ssrfSafeTransport)
	if !ok {
		t.Fatal("unexpected transport type")
	}

	// The hostname validation is skipped to emulate a public hostname that resolves to a loopback address
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := transport.direct.RoundTrip(req); err == nil {
		res.Body.Close()
		t.Error("expected direct connection to a loopback address to be refused")
	}
	if hits != 0 {
		t.Errorf("expected no requests, got %d", hits)
	}

	// A proxy listening on a loopback address is a valid configuration. It rejects the CONNECT request
	proxied, ok := transport.proxied.(*http.Transport)
	if !ok {
		t.Fatal("unexpected transport type")
	}
	proxied.Proxy = http.ProxyURL(serverURL)
	transport.proxy = proxied.Proxy
	req, err = http.NewRequest(http.MethodGet, "https://extensions.contoso.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := transport.RoundTrip(req); err == nil {
		res.Body.Close()
	}
	if hits != 1 {
		t.Errorf("expected the request to be sent to the proxy, got %d requests", hits)
	}
}
