package media

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
)

// targetPrivate reports whether host names an address the gateway must not
// dial on a client's behalf (loopback, RFC1918, link-local, metadata).
func targetPrivate(ctx context.Context, host string) bool {
	if host == "" {
		return true
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPrivateOrReservedIP(ip)
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return false
	}
	for _, ip := range ips {
		if isPrivateOrReservedIP(ip) {
			return true
		}
	}
	return false
}

func isPrivateOrReservedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// checkRedirectPublic is the CheckRedirect policy for every media client.
func checkRedirectPublic(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if targetPrivate(req.Context(), req.URL.Hostname()) {
		return errors.New("redirect to private or loopback address blocked")
	}
	return nil
}

// guardMediaRedirects returns a copy of client that refuses a redirect hop
// pointing at a loopback, RFC1918, or link-local address.
func guardMediaRedirects(client *http.Client) *http.Client {
	if client == nil {
		return &http.Client{CheckRedirect: checkRedirectPublic}
	}
	clone := *client
	clone.CheckRedirect = checkRedirectPublic
	return &clone
}
