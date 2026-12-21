package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type NetResolver struct{}

func (NetResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

type DestinationValidator struct {
	Resolver     Resolver
	AllowPrivate bool
}

func (v DestinationValidator) Validate(rawURL string) (*url.URL, error) {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return nil, errors.New("destination URL is invalid")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, errors.New("destination URL must use HTTP or HTTPS")
	}
	if parsed.User != nil {
		return nil, errors.New("destination URL must not contain credentials")
	}
	hostname := parsed.Hostname()
	if hostname == "" {
		return nil, errors.New("destination URL must include a hostname")
	}
	resolver := v.Resolver
	if resolver == nil {
		resolver = NetResolver{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addresses, err := resolver.LookupIPAddr(ctx, hostname)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("destination hostname could not be resolved")
	}
	for _, address := range addresses {
		if err := v.ValidateIP(address.IP); err != nil {
			return nil, err
		}
	}
	return parsed, nil
}

func (v DestinationValidator) ValidateIP(ip net.IP) error {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return errors.New("destination address is not allowed")
	}
	if v.AllowPrivate {
		if ip.IsUnspecified() || ip.IsMulticast() || isMetadataAddress(ip) {
			return errors.New("destination address is not allowed")
		}
		return nil
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || isMetadataAddress(ip) {
		return errors.New("private, loopback, link-local, and metadata destinations are disabled")
	}
	return nil
}

func isMetadataAddress(ip net.IP) bool {
	metadata := []string{"169.254.169.254", "169.254.170.2", "100.100.100.200", "192.0.0.192", "fd00:ec2::254"}
	for _, candidate := range metadata {
		if ip.Equal(net.ParseIP(candidate)) {
			return true
		}
	}
	return false
}

func SafeHTTPClient(validator DestinationValidator) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(addresses) == 0 {
				return nil, errors.New("destination resolution failed")
			}
			var lastError error
			for _, candidate := range addresses {
				if err := validator.ValidateIP(candidate.IP); err != nil {
					lastError = err
					continue
				}
				connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
				if err == nil {
					return connection, nil
				}
				lastError = err
			}
			if lastError == nil {
				lastError = errors.New("no permitted destination address")
			}
			return nil, lastError
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if _, err := validator.Validate(req.URL.String()); err != nil {
				return fmt.Errorf("redirect destination blocked: %w", err)
			}
			if sensitiveHeader(req.Header, "Authorization") && !sameOrigin(req.URL, via[0].URL) {
				req.Header.Del("Authorization")
			}
			req.Header.Del("X-Gotify-Key")
			if sameOrigin(req.URL, via[0].URL) {
				req.Header.Set("X-Gotify-Key", via[0].Header.Get("X-Gotify-Key"))
			}
			return nil
		},
	}
}

func sensitiveHeader(header http.Header, name string) bool {
	return strings.TrimSpace(header.Get(name)) != ""
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
