// Package provider talks to upstream APIs.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

var errBlocked = errors.New("upstream address is not allowed")

var metadata = []net.IP{net.ParseIP("100.100.100.200"), net.ParseIP("fd00:ec2::254")}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func checkIP(ip net.IP, allowLocal bool) error {
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return errBlocked
	}
	for _, m := range metadata {
		if ip.Equal(m) {
			return errBlocked
		}
	}
	if !allowLocal && (ip.IsLoopback() || ip.IsPrivate() || cgnat.Contains(ip)) {
		return fmt.Errorf("%w (set GATEWAY_ALLOW_LOCAL_UPSTREAM=1 for local upstreams)", errBlocked)
	}
	return nil
}

// CheckBaseURL validates a provider base URL when it is saved. The dialer
// re-checks the resolved address, which covers DNS rebinding.
func CheckBaseURL(raw string, allowLocal bool) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return errors.New("base_url must be an http(s) URL without credentials")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		return checkIP(ip, allowLocal)
	}
	if !allowLocal && u.Hostname() == "localhost" {
		return errBlocked
	}
	return nil
}

// NewClient returns the shared upstream client. It has no overall timeout
// because responses stream; callers bound requests with their context.
func NewClient(allowLocal bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return errBlocked
			}
			return checkIP(ip, allowLocal)
		}}
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           func(ctx context.Context, n, a string) (net.Conn, error) { return d.DialContext(ctx, n, a) },
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 5 * time.Minute,
		},
		// Never follow redirects: they would forward credentials elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
