// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package helpers

import (
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

const maxURLDecodeDepth = 10

var (
	dnsNameRegex              = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?)*$`)
	numericLabelRegex         = regexp.MustCompile(`^([0-9]+|0[xX].*)$`)
	percentEncodingRegex      = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	extensionPathSegmentRegex = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

	// Azure platform endpoint (WireServer), only reachable from within an Azure VM
	azureWireServer = netip.MustParseAddr("168.63.129.16")
	nat64Prefix     = netip.MustParsePrefix("64:ff9b::/96")
	thisNetwork     = netip.MustParsePrefix("0.0.0.0/8")
	carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10")
	reservedIPv4    = netip.MustParsePrefix("240.0.0.0/4")
)

// normalizeIP removes the zone and returns the IPv4 address embedded in IPv4-mapped and NAT64 addresses
func normalizeIP(ip netip.Addr) netip.Addr {
	ip = ip.WithZone("").Unmap()
	if nat64Prefix.Contains(ip) {
		b := ip.As16()
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return ip
}

// isHostLocalIP returns true if the address can only be a service of the local host or of its hypervisor,
// such as the instance metadata service. There is no valid reason to connect to any of these.
func isHostLocalIP(ip netip.Addr) bool {
	ip = normalizeIP(ip)
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() ||
		ip == azureWireServer || thisNetwork.Contains(ip) || reservedIPv4.Contains(ip)
}

// isInternalIP extends isHostLocalIP with the address ranges used by private networks
func isInternalIP(ip netip.Addr) bool {
	normalized := normalizeIP(ip)
	return isHostLocalIP(ip) || normalized.IsPrivate() || carrierGradeNAT.Contains(normalized)
}

// IsDangerousHostname checks if a hostname could lead to SSRF attacks.
// It fails closed: hostnames that are neither a DNS name nor a canonical IP address are dangerous.
func IsDangerousHostname(hostname string) bool {
	hostname = strings.TrimSuffix(strings.TrimPrefix(hostname, "["), "]")
	if strings.Contains(hostname, ":") {
		ip, err := netip.ParseAddr(hostname)
		return err != nil || ip.Zone() != "" || isInternalIP(ip)
	}

	hostname = strings.ToLower(strings.TrimSuffix(hostname, "."))
	if !dnsNameRegex.MatchString(hostname) {
		return true
	}
	// No TLD is a number, so this is an IPv4 address. ParseAddr only accepts the canonical notation while
	// some resolvers also accept shortened, decimal, octal, and hexadecimal notations (127.1, 0x7f000001)
	if numericLabelRegex.MatchString(hostname[strings.LastIndex(hostname, ".")+1:]) {
		ip, err := netip.ParseAddr(hostname)
		return err != nil || isInternalIP(ip)
	}
	return strings.Contains(hostname, "localhost") ||
		hostname == "metadata.google.internal" || hostname == "metadata.azure.internal"
}

// ContainsPathTraversal checks for path traversal patterns, including the ones hidden by URL encoding.
// Paths that are still encoded after maxURLDecodeDepth rounds are considered dangerous.
func ContainsPathTraversal(path string) bool {
	for i := 0; i <= maxURLDecodeDepth; i++ {
		if strings.Contains(path, "..") {
			return true
		}
		// Unlike url.PathUnescape, this decodes the valid escape sequences even if there are invalid ones
		decoded := percentEncodingRegex.ReplaceAllStringFunc(path, func(s string) string {
			b, _ := hex.DecodeString(s[1:])
			return string(b)
		})
		if decoded == path {
			return false
		}
		path = decoded
	}
	return true
}

func validateAbsoluteURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.Errorf("URL scheme %q is not allowed", u.Scheme)
	}
	if u.User != nil {
		return errors.New("URL must not contain user information")
	}
	if u.Hostname() == "" {
		return errors.New("URL must contain a hostname")
	}
	if IsDangerousHostname(u.Hostname()) {
		return errors.Errorf("URL contains dangerous hostname that could lead to SSRF: %s", u.Hostname())
	}
	return nil
}

// ValidateURLForSSRF validates a URL to prevent SSRF attacks. Relative paths, such as ARM resource IDs, are valid.
// The URL is parsed as is, exactly as an HTTP client would do. Decoding it first would hide the actual host.
func ValidateURLForSSRF(rawURL string) error {
	if strings.ContainsFunc(rawURL, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '\\' }) {
		return errors.Errorf("URL contains invalid characters: %q", rawURL)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return errors.Wrap(err, "invalid URL format")
	}
	if ContainsPathTraversal(u.EscapedPath()) {
		return errors.Errorf("URL path contains path traversal pattern: %s", u.EscapedPath())
	}
	if u.Scheme == "" && u.Host == "" {
		return nil
	}
	return validateAbsoluteURL(u)
}

// ValidateEndpointURL validates a base URL that is going to be extended with a path before it is requested.
// It must be an HTTPS URL without query or fragment as those would swallow the path.
func ValidateEndpointURL(rawURL string) error {
	if err := ValidateURLForSSRF(rawURL); err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(rawURL), "https://") {
		return errors.Errorf("URL must start with https://: %q", rawURL)
	}
	if strings.ContainsAny(rawURL, "?#") {
		return errors.Errorf("URL must not contain a query or a fragment: %q", rawURL)
	}
	return nil
}

// ValidateAzureStackPortalURL validates that a tenant portal URL has the format https://portal.<location>.<fqdn>[/].
// The FQDN is used to build the URL of every other Azure Stack Hub endpoint.
func ValidateAzureStackPortalURL(portalURL, location string) error {
	prefix := fmt.Sprintf("https://portal.%s.", location)
	if !strings.HasPrefix(portalURL, prefix) {
		return errors.Errorf("portalURL needs to start with %s ", prefix)
	}
	host := strings.TrimSuffix(strings.TrimPrefix(portalURL, "https://"), "/")
	if !dnsNameRegex.MatchString(host) || IsDangerousHostname(host) {
		return errors.Errorf("portalURL %q is invalid, the expected format is %s<fqdn>/", portalURL, prefix)
	}
	return nil
}

// ValidateExtensionPathSegment validates a value used as a single path segment of an extension URL
func ValidateExtensionPathSegment(segment string) error {
	if !extensionPathSegmentRegex.MatchString(segment) {
		return errors.Errorf("%q is invalid. It can contain only letters, numbers, underscores, periods, and hyphens, and it cannot start with a period or a hyphen", segment)
	}
	return nil
}

// ssrfSafeTransport validates every request, including the ones that result from following a redirect
type ssrfSafeTransport struct {
	direct  http.RoundTripper
	proxied http.RoundTripper
	proxy   func(*http.Request) (*url.URL, error)
}

// RoundTrip implements http.RoundTripper
func (t *ssrfSafeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := validateAbsoluteURL(req.URL); err != nil {
		return nil, err
	}
	if req.URL.Scheme != "https" {
		return nil, errors.Errorf("refusing to send a request to %s, HTTPS is required", req.URL.Redacted())
	}
	if t.proxy != nil {
		proxyURL, err := t.proxy(req)
		if err != nil {
			return nil, err
		}
		if proxyURL != nil {
			return t.proxied.RoundTrip(req)
		}
	}
	return t.direct.RoundTrip(req)
}

// rejectHostLocalAddress is called once the hostname is resolved and before the connection is established,
// so it cannot be bypassed using DNS records. Private addresses are allowed as Azure Stack Hub endpoints
// usually resolve to them.
func rejectHostLocalAddress(_, address string, _ syscall.RawConn) error {
	addrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if isHostLocalIP(addrPort.Addr()) {
		return errors.Errorf("refusing to connect to %s", address)
	}
	return nil
}

// NewSSRFSafeHTTPClient returns an HTTP client suitable for requesting URLs that are part of the api model
func NewSSRFSafeHTTPClient(timeout time.Duration) *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{Timeout: timeout, Transport: &ssrfSafeTransport{direct: http.DefaultTransport}}
	}

	// The client is short-lived, do not leave idle connections behind
	proxied := base.Clone()
	proxied.DisableKeepAlives = true

	// Requests sent through a proxy are not subject to the address check. The proxy is set by the operator,
	// it can be a local process, and it is responsible for resolving the hostname
	direct := proxied.Clone()
	direct.Proxy = nil
	direct.DialTLSContext = nil
	direct.DialContext = (&net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   rejectHostLocalAddress,
	}).DialContext

	return &http.Client{
		Timeout:   timeout,
		Transport: &ssrfSafeTransport{direct: direct, proxied: proxied, proxy: base.Proxy},
	}
}
