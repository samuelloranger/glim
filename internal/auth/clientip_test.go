package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		remote, xff, want string
	}{
		{"203.0.113.7:1", "", "203.0.113.7"},
		{"203.0.113.7:1", "1.2.3.4", "203.0.113.7"},               // untrusted peer: XFF ignored
		{"172.18.0.2:1", "198.51.100.9", "198.51.100.9"},          // proxy on a private net
		{"127.0.0.1:1", "6.6.6.6, 198.51.100.9", "198.51.100.9"},  // right-most untrusted hop
		{"127.0.0.1:1", "198.51.100.9, 10.0.0.5", "198.51.100.9"}, // skip trusted hops
		{"127.0.0.1:1", "192.168.1.20", "192.168.1.20"},           // all trusted: the hop the proxy appended
		{"127.0.0.1:1", "10.9.9.9, 192.168.1.20", "192.168.1.20"}, // a client-prepended private entry cannot pick the key
		{"[::1]:1", "2001:db8::1", "2001:db8::1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r); got != c.want {
			t.Errorf("ClientIP(%s, %q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestThrottleKey(t *testing.T) {
	cases := map[string]string{
		"203.0.113.5":               "203.0.113.5",
		"::ffff:203.0.113.5":        "203.0.113.5",
		"2001:db8:1:2:aaaa::1":      "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb:cccc::9": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":           "2001:db8:1:3::/64",
		"not-an-ip":                 "not-an-ip",
	}
	for in, want := range cases {
		if got := ThrottleKey(in); got != want {
			t.Errorf("ThrottleKey(%q) = %q, want %q", in, got, want)
		}
	}
}
