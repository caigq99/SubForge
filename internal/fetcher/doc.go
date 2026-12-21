// Package fetcher retrieves remote subscription text with bounded, validated HTTP access.
//
// By default it rejects loopback, link-local, unspecified, multicast, RFC1918,
// and IPv6 ULA destinations, including cloud metadata addresses. AllowPrivate
// permits RFC1918 and ULA destinations for self-hosted subscriptions, but does
// not permit loopback, link-local, unspecified, or multicast. AllowUnsafeAddresses
// is a separate explicit test/development escape hatch for those hard blocks.
// DNS results are checked and connections are made directly to checked IPs;
// redirects receive the same checks. URL credentials and query strings are
// never included in errors.
package fetcher
