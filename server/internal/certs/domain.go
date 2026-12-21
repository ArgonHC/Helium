package certs

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// ErrInvalidDomain is returned for values that are neither a host name nor
// an IP address.
var ErrInvalidDomain = errors.New("certs: not a valid host name or IP address")

// NormalizeDomain turns user input into the canonical host name Helium
// stores: lower case, without scheme, port, path or trailing dot,
// internationalized names in their ASCII (punycode) form and IPv6
// addresses without brackets.
func NormalizeDomain(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Port() != "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
			return "", ErrInvalidDomain
		}
		s = u.Hostname()
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" || len(s) > 253 {
		return "", ErrInvalidDomain
	}
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		// IPv6 addresses cannot be used: HELIUM_DOMAIN and the TURN and
		// WebRTC addresses expect a host name or an IPv4 address.
		ip = ip.Unmap()
		if !ip.Is4() {
			return "", ErrInvalidDomain
		}
		return ip.String(), nil
	}
	ascii, err := idna.Lookup.ToASCII(strings.ToLower(s))
	if err != nil || ascii == "" || len(ascii) > 253 {
		return "", ErrInvalidDomain
	}
	for _, label := range strings.Split(ascii, ".") {
		if !validLabel(label) {
			return "", ErrInvalidDomain
		}
	}
	// A name made only of digits and dots would be read as an IPv4 address.
	if strings.Trim(ascii, "0123456789.") == "" {
		return "", ErrInvalidDomain
	}
	return ascii, nil
}

func validLabel(l string) bool {
	if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// IsIP reports whether domain is an IP address.
func IsIP(domain string) bool {
	_, err := netip.ParseAddr(strings.Trim(domain, "[]"))
	return err == nil
}

// IsLocalName reports whether domain cannot get a certificate from a
// public CA: IP addresses, single labels and reserved or LAN-only suffixes.
func IsLocalName(domain string) bool {
	if IsIP(domain) || !strings.Contains(domain, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".test", ".example", ".invalid"} {
		if strings.HasSuffix(domain, suffix) {
			return true
		}
	}
	return false
}

// HostForURL returns domain as it is written in a URL (IPv6 in brackets).
func HostForURL(domain string) string {
	if ip, err := netip.ParseAddr(domain); err == nil && ip.Is6() {
		return "[" + domain + "]"
	}
	return domain
}

// PublicURL returns base (https://host[:port]) with its host replaced by
// domain; the port is kept.
func PublicURL(base, domain string) string {
	port := ""
	if u, err := url.Parse(base); err == nil {
		port = u.Port()
	}
	out := "https://" + HostForURL(domain)
	if port != "" && port != "443" {
		if _, err := strconv.Atoi(port); err == nil {
			out += ":" + port
		}
	}
	return out
}
