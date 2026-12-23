package enterprise

import (
	"errors"
	"fmt"
	"net"
	"net/http"
)

// BindInterface pins both planes to a single Docker network. Never fall back
// to wildcard listeners on lookup errors or ambiguous addressing.
func (c *Config) BindInterface(name string) error {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return fmt.Errorf("VEKEN_MCP_BIND_IFACE: %w", err)
	}
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return errors.New("VEKEN_MCP_BIND_IFACE must be an active non-loopback interface")
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return err
	}
	return c.bindIPv4(addrs)
}

func (c *Config) bindIPv4(addrs []net.Addr) error {
	var network *net.IPNet
	for _, addr := range addrs {
		ip, ok := addr.(*net.IPNet)
		if !ok || ip.IP.To4() == nil || !ip.IP.IsGlobalUnicast() {
			continue
		}
		ones, bits := ip.Mask.Size()
		if network != nil || ones == 0 || bits != 32 {
			return errors.New("ambiguous VEKEN_MCP_BIND_IFACE IPv4 network")
		}
		network = ip
	}
	if network == nil {
		return errors.New("VEKEN_MCP_BIND_IFACE has no usable IPv4 address")
	}
	_, dataPort, err := net.SplitHostPort(c.DataAddr)
	if err != nil {
		return err
	}
	_, adminPort, err := net.SplitHostPort(c.AdminAddr)
	if err != nil {
		return err
	}
	c.DataAddr = net.JoinHostPort(network.IP.String(), dataPort)
	c.AdminAddr = net.JoinHostPort(network.IP.String(), adminPort)
	c.bindNetwork = network
	return nil
}

// RestrictIngress checks the actual peer before routing, including healthz.
// Forwarded headers never participate in this decision.
func (c *Config) RestrictIngress(next http.Handler) http.Handler {
	if c.bindNetwork == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !c.bindNetwork.Contains(net.ParseIP(host)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
