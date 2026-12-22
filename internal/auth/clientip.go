package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// TrustedPeer reports whether ip is loopback or private (a reverse proxy).
func TrustedPeer(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate()
}

// RemoteIP is the host part of the direct peer address.
func RemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ClientIP is the client address of a request. X-Forwarded-For is believed only
// when the direct peer is loopback or private (a reverse proxy); then the
// right-most untrusted hop wins.
func ClientIP(r *http.Request) string {
	peer := RemoteIP(r)
	if !TrustedPeer(peer) {
		return peer
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		for _, h := range strings.Split(v, ",") {
			if h = strings.TrimSpace(h); h != "" {
				hops = append(hops, h)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if !TrustedPeer(hops[i]) {
			return hops[i]
		}
	}
	// Every hop is a loopback or private address: the client is on a private
	// network. The right-most hop was appended by the proxy that connected to
	// us, so the client cannot choose it here; never take the left-most entry,
	// which the client controls. A client on a private network can still
	// prepend a public address that the loop above returns, because private
	// hops are skipped as proxies; per-account backoff and the per-preview
	// unlock cap bound what that buys.
	if len(hops) > 0 {
		return hops[len(hops)-1]
	}
	return peer
}

// ThrottleKey maps a client address to the key limits count it under. IPv6
// clients share their /64: one host owns the whole prefix, so rotating
// addresses inside it must not buy more attempts. IPv4, including IPv4-mapped
// IPv6, keys on the address.
func ThrottleKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is6() {
		return netip.PrefixFrom(a, 64).Masked().String()
	}
	return a.String()
}

// ClientKey is the ThrottleKey of the request's ClientIP. Every per-client
// limit must key on it rather than on the raw address.
func ClientKey(r *http.Request) string { return ThrottleKey(ClientIP(r)) }
