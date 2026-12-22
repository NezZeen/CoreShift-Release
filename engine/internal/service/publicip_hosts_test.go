package service

import (
	"net/netip"
	"net/url"
	"testing"
)

// TestPublicIPLookupsAreNamedByHost: a lookup by bare IP bypasses a server's
// rules by domain and reports the server's own address.
func TestPublicIPLookupsAreNamedByHost(t *testing.T) {
	for _, u := range ipLookups {
		p, err := url.Parse(u)
		if err != nil {
			t.Fatalf("%s: %v", u, err)
		}
		if _, err := netip.ParseAddr(p.Hostname()); err == nil {
			t.Errorf("%s is looked up by IP; name the host", u)
		}
	}
}
