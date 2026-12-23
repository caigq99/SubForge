package fetcher

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

type fakeResolver map[string][]netip.Addr

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	ips, ok := r[host]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return ips, nil
}

func localOptions() Options { return Options{AllowUnsafeAddresses: true} }

func privateTestServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range interfaces {
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err != nil || ip.To4() == nil || ip.IsLoopback() {
				continue
			}
			listener, err := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
			if err != nil {
				continue
			}
			server := httptest.NewUnstartedServer(handler)
			server.Listener = listener
			server.Start()
			t.Cleanup(server.Close)
			return server
		}
	}
	t.Skip("no non-loopback IPv4 interface available")
	return nil
}

func TestFetchSuccessAndMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "test-agent" || r.Header.Get("X-Extra") != "yes" {
			t.Errorf("request headers missing")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("subscription-userinfo", "upload=1; download=2; total=3")
		_, _ = w.Write([]byte("subscription"))
	}))
	defer server.Close()
	opts := localOptions()
	opts.UserAgent, opts.Headers = "test-agent", http.Header{"X-Extra": []string{"yes"}}
	got, err := New(opts).Fetch(context.Background(), server.URL+"/sub")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Body) != "subscription" || got.FinalURL != server.URL+"/sub" || got.StatusCode != 200 || got.ContentType != "text/plain; charset=utf-8" || got.SubscriptionUserInfo == "" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestFetchUserAgentDefaultsAndOverrides(t *testing.T) {
	tests := []struct {
		name    string
		options Options
		want    string
	}{
		{name: "default", want: "clash-verge/2.0 SubForge/1.0"},
		{name: "option override", options: Options{UserAgent: "custom-option"}, want: "custom-option"},
		{name: "header override", options: Options{Headers: http.Header{"User-Agent": []string{"custom-header"}}}, want: "custom-header"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("User-Agent"); got != test.want {
					t.Errorf("User-Agent = %q, want %q", got, test.want)
				}
				_, _ = w.Write([]byte("ok"))
			}))
			defer server.Close()
			opts := localOptions()
			opts.Headers = make(http.Header)
			for key, values := range test.options.Headers {
				for _, value := range values {
					opts.Headers.Add(key, value)
				}
			}
			opts.UserAgent = test.options.UserAgent
			if _, err := New(opts).Fetch(context.Background(), server.URL); err != nil {
				t.Fatal("Fetch failed")
			}
		})
	}
}

func TestFetchBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("12345")) }))
	defer server.Close()
	opts := localOptions()
	opts.MaxBodySize = 4
	if _, err := New(opts).Fetch(context.Background(), server.URL); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestFetchTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer server.Close()
	opts := localOptions()
	opts.Timeout = 20 * time.Millisecond
	if _, err := New(opts).Fetch(context.Background(), server.URL); err == nil {
		t.Fatal("expected timeout")
	}
}

func TestFetchRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/one":
			http.Redirect(w, r, "/two", http.StatusFound)
		case "/two":
			http.Redirect(w, r, "/done", http.StatusFound)
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer server.Close()
	opts := localOptions()
	opts.MaxRedirects = 2
	got, err := New(opts).Fetch(context.Background(), server.URL+"/one")
	if err != nil {
		t.Fatal(err)
	}
	if got.FinalURL != server.URL+"/done" {
		t.Fatalf("final URL %q", got.FinalURL)
	}
}

func TestFetchRedirectBlocked(t *testing.T) {
	for _, target := range []string{"http://127.0.0.1:9/secret", "http://169.254.169.254/latest/meta-data"} {
		t.Run(target, func(t *testing.T) {
			server := privateTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target, http.StatusFound) }))
			opts := Options{AllowPrivate: true}
			if _, err := New(opts).Fetch(context.Background(), server.URL+"/"); !errors.Is(err, ErrBlockedAddress) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestFetchRedirectToBadScheme(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///tmp/secret?token=hidden", http.StatusFound)
	}))
	defer server.Close()
	if _, err := New(localOptions()).Fetch(context.Background(), server.URL); !errors.Is(err, ErrBadScheme) {
		t.Fatalf("got %v", err)
	}
}

func TestFetchRedirectLimitAndLoop(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, r.URL.Path, http.StatusFound) }))
	defer server.Close()
	opts := localOptions()
	opts.MaxRedirects = 2
	if _, err := New(opts).Fetch(context.Background(), server.URL+"/loop"); !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("got %v", err)
	}
}

func TestFetchStatusSchemeAndSecretRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer server.Close()
	if _, err := New(localOptions()).Fetch(context.Background(), server.URL); !errors.Is(err, ErrHTTPStatus) {
		t.Fatalf("got %v", err)
	}
	for _, raw := range []string{"file:///tmp/secret?token=hidden", "http://user:password@127.0.0.1:80/path?token=hidden"} {
		_, err := New(Options{}).Fetch(context.Background(), raw)
		if err == nil {
			t.Fatal("expected rejection")
		}
		if strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), "hidden") || strings.Contains(err.Error(), "user:") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
	if _, err := New(Options{}).Fetch(context.Background(), "file:///tmp/x"); !errors.Is(err, ErrBadScheme) {
		t.Fatalf("got %v", err)
	}
}

func TestAddressPolicyAndInjectedResolver(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "10.2.3.4", "169.254.169.254", "[fd00:ec2::254]", "[::]", "224.0.0.1"} {
		_, err := New(Options{}).Fetch(context.Background(), "http://"+host+"/")
		if !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: got %v", host, err)
		}
	}
	for name, ip := range map[string]netip.Addr{"private": netip.MustParseAddr("10.4.3.2"), "metadata": netip.MustParseAddr("169.254.169.254"), "ec2v6": netip.MustParseAddr("fd00:ec2::254")} {
		t.Run(name, func(t *testing.T) {
			opts := Options{Resolver: fakeResolver{"fake.invalid": {ip}}}
			if _, err := New(opts).Fetch(context.Background(), "http://fake.invalid/"); !errors.Is(err, ErrBlockedAddress) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPrivateAllowedOnlyWithOptIn(t *testing.T) {
	resolver := fakeResolver{"private.invalid": {netip.MustParseAddr("10.0.0.8")}}
	// The resolver policy can be exercised without connecting by testing the shared validator.
	f := New(Options{Resolver: resolver})
	if _, err := f.resolveAllowed(context.Background(), "private.invalid"); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("default policy: %v", err)
	}
	f = New(Options{Resolver: resolver, AllowPrivate: true})
	ips, err := f.resolveAllowed(context.Background(), "private.invalid")
	if err != nil || len(ips) != 1 {
		t.Fatalf("private opt-in: ips=%v err=%v", ips, err)
	}
	if f.allowed(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("AllowPrivate must not permit loopback")
	}
	if f.allowed(netip.MustParseAddr("fd00:ec2::254")) {
		t.Fatal("AllowPrivate must not permit the IPv6 metadata endpoint")
	}
	unsafe := New(Options{AllowUnsafeAddresses: true})
	if !unsafe.allowed(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("explicit unsafe test option should permit loopback")
	}
}
