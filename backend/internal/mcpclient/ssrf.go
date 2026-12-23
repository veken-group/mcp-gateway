package mcpclient

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrBlockedNetwork indicates an outbound connection targeted a restricted private or local network.
	ErrBlockedNetwork = errors.New("upstream network address is blocked by SSRF policy")
	cgnatPrefix       = netip.MustParsePrefix("100.64.0.0/10")
)

// NetworkPolicy governs outbound upstream IP and hostname validation for SSRF protection.
type NetworkPolicy struct {
	BlockPrivateNetworks bool
	targets              []networkTarget
}
type networkTarget struct {
	scheme, host, port string
	prefix             netip.Prefix
}

// Every private exception names a port. Hostname exceptions additionally require a scheme.
func ParseNetworkPolicy(block bool, entries []string) (NetworkPolicy, error) {
	p := NetworkPolicy{BlockPrivateNetworks: block}
	for _, raw := range entries {
		t := networkTarget{}
		entry := strings.TrimSpace(raw)
		invalid := fmt.Errorf("invalid upstream allowlist entry %q: require scheme://host:port or ip[/prefix]:port", entry)
		if strings.Contains(entry, "://") {
			u, e := url.Parse(entry)
			if e != nil || u.User != nil || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(u.Hostname(), "*%") {
				return NetworkPolicy{}, invalid
			}
			t.scheme, t.host, t.port = u.Scheme, strings.ToLower(u.Hostname()), u.Port()
		} else {
			host, port, e := net.SplitHostPort(entry)
			if e != nil {
				return NetworkPolicy{}, invalid
			}
			t.port = port
			if ip, e := netip.ParseAddr(host); e == nil && ip.Zone() == "" {
				ip = ip.Unmap()
				t.prefix = netip.PrefixFrom(ip, ip.BitLen())
			} else if prefix, e := netip.ParsePrefix(host); e == nil {
				t.prefix = prefix.Masked()
			} else {
				return NetworkPolicy{}, invalid
			}
		}
		n, e := strconv.ParseUint(t.port, 10, 16)
		if e != nil || n == 0 || strconv.Itoa(int(n)) != t.port {
			return NetworkPolicy{}, invalid
		}
		p.targets = append(p.targets, t)
	}
	return p, nil
}

func (p NetworkPolicy) ValidateIP(ip netip.Addr) error {
	if !p.BlockPrivateNetworks {
		return nil
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || cgnatPrefix.Contains(ip) {
		return fmt.Errorf("%w: %s", ErrBlockedNetwork, ip)
	}
	return nil
}

func (p NetworkPolicy) resolve(ctx context.Context, scheme, host, port string) ([]netip.Addr, error) {
	host = strings.ToLower(host)
	exact := false
	for _, t := range p.targets {
		if t.host == host && t.port == port && t.scheme == scheme {
			exact = true
			break
		}
	}
	ip, e := netip.ParseAddr(host)
	literal := e == nil
	ips := []netip.Addr{ip}
	if !literal {
		if strings.TrimSuffix(host, ".") == "metadata.google.internal" {
			return nil, ErrBlockedNetwork
		}
		lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ips, e = net.DefaultResolver.LookupNetIP(lookup, "ip", host)
		if e != nil || len(ips) == 0 {
			return nil, fmt.Errorf("%w: unresolved host", ErrBlockedNetwork)
		}
	}
	for _, addr := range ips {
		addr = addr.Unmap()
		if p.ValidateIP(addr) == nil || (exact && (literal || addr.IsPrivate())) {
			continue
		}
		allowed := false
		for _, t := range p.targets {
			if t.port == port && t.prefix.Contains(addr) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("%w: %s", ErrBlockedNetwork, addr)
		}
	}
	return ips, nil
}

func (p NetworkPolicy) ValidateURL(ctx context.Context, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return ErrBlockedNetwork
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	if n, e := strconv.ParseUint(port, 10, 16); e != nil || n == 0 {
		return ErrBlockedNetwork
	}
	if !p.BlockPrivateNetworks {
		return nil
	}
	_, err = p.resolve(ctx, u.Scheme, u.Hostname(), port)
	return err
}

// Keep scheme validation at the dial boundary and pin the actual resolved IP.
// No environment proxy or second resolution can change the destination.
func (p NetworkPolicy) NewHTTPTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	dial := func(ctx context.Context, scheme, network, address string) (net.Conn, error) {
		if !p.BlockPrivateNetworks {
			return dialer.DialContext(ctx, network, address)
		}
		host, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		ips, e := p.resolve(ctx, scheme, host, port)
		if e != nil {
			return nil, e
		}
		for _, ip := range ips {
			var conn net.Conn
			conn, e = dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if e == nil {
				return conn, nil
			}
		}
		return nil, e
	}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dial(ctx, "http", network, address)
		},
		DialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			raw, e := dial(ctx, "https", network, address)
			if e != nil {
				return nil, e
			}
			host, _, _ := net.SplitHostPort(address)
			conn := tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}})
			timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if e := conn.HandshakeContext(timeout); e != nil {
				raw.Close()
				return nil, e
			}
			return conn, nil
		},
		ForceAttemptHTTP2: true, MaxIdleConns: 128, MaxIdleConnsPerHost: 16,
		IdleConnTimeout: 90 * time.Second, ExpectContinueTimeout: time.Second,
	}
}

var (
	defaultTransportMu sync.RWMutex
	defaultTransport   = (NetworkPolicy{}).NewHTTPTransport()
)

// SetDefaultNetworkPolicy updates the package-level transport used by discovery and health probes.
func SetDefaultNetworkPolicy(policy NetworkPolicy) {
	t := policy.NewHTTPTransport()
	defaultTransportMu.Lock()
	old := defaultTransport
	defaultTransport = t
	defaultTransportMu.Unlock()
	if old != nil {
		old.CloseIdleConnections()
	}
}

// DefaultHTTPTransport returns the shared transport configured by SetDefaultNetworkPolicy.
func DefaultHTTPTransport() *http.Transport {
	defaultTransportMu.RLock()
	t := defaultTransport
	defaultTransportMu.RUnlock()
	return t
}
