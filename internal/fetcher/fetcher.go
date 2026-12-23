package fetcher

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var (
	ErrBlockedAddress   = errors.New("fetch destination address is blocked")
	ErrTooManyRedirects = errors.New("too many redirects")
	ErrBodyTooLarge     = errors.New("response body too large")
	ErrBadScheme        = errors.New("unsupported URL scheme")
	ErrHTTPStatus       = errors.New("unexpected HTTP status")
)

// Resolver resolves hostnames to IP addresses. It is injectable for deterministic tests.
type Resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

// Options configures a Fetcher. Zero values use the documented defaults.
type Options struct {
	Timeout              time.Duration
	MaxBodySize          int64
	MaxRedirects         int
	UserAgent            string
	Headers              http.Header
	AllowPrivate         bool
	AllowUnsafeAddresses bool
	Resolver             Resolver
}

// Fetcher retrieves bounded HTTP(S) resources while defending against SSRF.
type Fetcher struct {
	opts     Options
	resolver Resolver
}

// Result contains a successful response and its useful subscription metadata.
type Result struct {
	Body                 []byte
	FinalURL             string
	StatusCode           int
	ContentType          string
	SubscriptionUserInfo string
}

// New constructs a Fetcher with sane defaults.
func New(options Options) *Fetcher {
	if options.Timeout <= 0 {
		options.Timeout = 15 * time.Second
	}
	if options.MaxBodySize <= 0 {
		options.MaxBodySize = 10 << 20
	}
	if options.MaxRedirects <= 0 {
		options.MaxRedirects = 5
	}
	if options.UserAgent == "" {
		options.UserAgent = options.Headers.Get("User-Agent")
		if options.UserAgent == "" {
			options.UserAgent = "clash-verge/2.0 SubForge/1.0"
		}
	}
	if options.Headers == nil {
		options.Headers = make(http.Header)
	} else {
		options.Headers = options.Headers.Clone()
	}
	resolver := options.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &Fetcher{opts: options, resolver: resolver}
}

// Fetch retrieves url, rejecting non-HTTP(S) schemes and non-2xx responses.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (*Result, error) {
	if f == nil {
		return nil, errors.New("fetcher is nil")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.Hostname() == "" {
		return nil, ErrBadScheme
	}
	u.Scheme = strings.ToLower(u.Scheme)
	ctx, cancel := context.WithTimeout(ctx, f.opts.Timeout)
	defer cancel()

	transport := &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext:     f.dialContext,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > f.opts.MaxRedirects {
			return ErrTooManyRedirects
		}
		if err := f.validateURL(ctx, req.URL); err != nil {
			return err
		}
		return nil
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrBadScheme
	}
	for key, values := range f.opts.Headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	request.Header.Set("User-Agent", f.opts.UserAgent)
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return nil, ErrBlockedAddress
		}
		if errors.Is(err, ErrTooManyRedirects) {
			return nil, ErrTooManyRedirects
		}
		if errors.Is(err, ErrBadScheme) {
			return nil, ErrBadScheme
		}
		return nil, errors.New("fetch request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: %d", ErrHTTPStatus, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, f.opts.MaxBodySize+1))
	if err != nil {
		return nil, errors.New("read response failed")
	}
	if int64(len(body)) > f.opts.MaxBodySize {
		return nil, ErrBodyTooLarge
	}
	return &Result{Body: body, FinalURL: response.Request.URL.String(), StatusCode: response.StatusCode, ContentType: response.Header.Get("Content-Type"), SubscriptionUserInfo: response.Header.Get("subscription-userinfo")}, nil
}

func (f *Fetcher) validateURL(ctx context.Context, u *url.URL) error {
	if u == nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.Hostname() == "" {
		return ErrBadScheme
	}
	_, err := f.resolveAllowed(ctx, u.Hostname())
	return err
}

func (f *Fetcher) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("fetch connection failed")
	}
	ips, err := f.resolveAllowed(ctx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range ips {
		conn, dialErr := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	_ = lastErr
	return nil, errors.New("fetch connection failed")
}

func (f *Fetcher) resolveAllowed(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if !f.allowed(ip) {
			return nil, ErrBlockedAddress
		}
		return []netip.Addr{ip}, nil
	}
	ips, err := f.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("hostname resolution failed")
	}
	for _, ip := range ips {
		if !f.allowed(ip) {
			return nil, ErrBlockedAddress
		}
	}
	return ips, nil
}

func (f *Fetcher) allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip == netip.MustParseAddr("fd00:ec2::254") || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return f.opts.AllowUnsafeAddresses
	}
	return !ip.IsPrivate() || f.opts.AllowPrivate || f.opts.AllowUnsafeAddresses
}
