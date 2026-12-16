package mcpclient

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	// ErrBlockedNetwork indicates an outbound connection targeted a restricted private or local network.
	ErrBlockedNetwork = errors.New("upstream network address is blocked by SSRF policy")
	cgnatPrefix       = netip.MustParsePrefix("100.64.0.0/10")
)

// NetworkPolicy governs outbound upstream IP validation for SSRF protection.
type NetworkPolicy struct {
	BlockPrivateNetworks bool
	AllowedCIDRs         []netip.Prefix
}

// ParseNetworkPolicy parses string CIDR allowlists into a validated NetworkPolicy.
func ParseNetworkPolicy(blockPrivate bool, cidrs []string) (NetworkPolicy, error) {
	policy := NetworkPolicy{BlockPrivateNetworks: blockPrivate}
	for _, raw := range cidrs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return NetworkPolicy{}, fmt.Errorf("allowed CIDR must not be empty")
		}
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return NetworkPolicy{}, fmt.Errorf("invalid CIDR %q: %w", raw, err)
		}
		policy.AllowedCIDRs = append(policy.AllowedCIDRs, prefix)
	}
	return policy, nil
}

// ValidateIP checks whether ip is permitted by the network policy.
func (p NetworkPolicy) ValidateIP(ip netip.Addr) error {
	if !p.BlockPrivateNetworks {
		return nil
	}
	ip = ip.Unmap()
	for _, prefix := range p.AllowedCIDRs {
		if prefix.Contains(ip) {
			return nil
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || cgnatPrefix.Contains(ip) {
		return fmt.Errorf("%w: %s", ErrBlockedNetwork, ip.String())
	}
	return nil
}

// NewHTTPTransport constructs a pooled http.Transport enforcing p at dial time.
func (p NetworkPolicy) NewHTTPTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_ string, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			return p.ValidateIP(addr)
		},
	}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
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
