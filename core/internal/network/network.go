// Package network reports interface, address, route and DNS state and applies
// NetworkManager changes through the privileged helper.
package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"regexp"
	"strings"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
)

// Address is an interface address.
type Address struct {
	Family    string `json:"family"`
	Address   string `json:"address"`
	PrefixLen int    `json:"prefixLen"`
	Scope     string `json:"scope,omitempty"`
}

// Interface is a network interface.
type Interface struct {
	Name      string    `json:"name"`
	MAC       string    `json:"mac,omitempty"`
	State     string    `json:"state"`
	MTU       int       `json:"mtu"`
	Addresses []Address `json:"addresses"`
	RxBytes   uint64    `json:"rxBytes,omitempty"`
	TxBytes   uint64    `json:"txBytes,omitempty"`
	Default   bool      `json:"defaultRoute"`
	Virtual   bool      `json:"virtual"`
}

// Route is a routing table entry.
type Route struct {
	Destination string `json:"destination"`
	Gateway     string `json:"gateway,omitempty"`
	Device      string `json:"device"`
	Protocol    string `json:"protocol,omitempty"`
	Metric      int    `json:"metric,omitempty"`
}

// DNSConfig is resolver state.
type DNSConfig struct {
	Servers []string `json:"servers"`
	Search  []string `json:"search"`
	Source  string   `json:"source"`
}

// Status is the complete network snapshot.
type Status struct {
	Hostname       string      `json:"hostname"`
	Interfaces     []Interface `json:"interfaces"`
	Routes         []Route     `json:"routes"`
	DNS            DNSConfig   `json:"dns"`
	DefaultGateway string      `json:"defaultGateway,omitempty"`
	PrimaryIP      string      `json:"primaryIp,omitempty"`
	LinkUp         bool        `json:"linkUp"`
	Helper         bool        `json:"helperAvailable"`
}

// Service provides network management.
type Service struct {
	runner *platform.ExecRunner
	client *privileged.Client
	logger *slog.Logger
}

// New creates the network service.
func New(runner *platform.ExecRunner, client *privileged.Client, logger *slog.Logger) *Service {
	return &Service{runner: runner, client: client, logger: logger}
}

// Status collects current network state using the kernel interfaces plus
// optional iproute2 details.
func (s *Service) Status(ctx context.Context) (Status, error) {
	st := Status{Hostname: platform.ReadHostname()}
	counters, _ := platform.ReadNetCounters()

	ifaces, err := net.Interfaces()
	if err != nil {
		return st, fmt.Errorf("list interfaces: %w", err)
	}

	ipAddrs := map[string][]Address{}
	ipRoutes, err := s.ipRoutes(ctx)
	if err == nil {
		st.Routes = ipRoutes
	}
	if s.runner.Available("ip") {
		if res, err := s.runner.Run(ctx, "ip", "-j", "addr", "show"); err == nil {
			ipAddrs = parseIPAddr(res.Stdout)
		}
	}

	st.Interfaces = make([]Interface, 0, len(ifaces))
	for _, ni := range ifaces {
		iface := Interface{
			Name: ni.Name, MAC: ni.HardwareAddr.String(), MTU: ni.MTU,
			State: ifaceState(ni), Virtual: isVirtual(ni.Name),
			Addresses: ipAddrs[ni.Name],
		}
		if iface.Addresses == nil {
			addrs, _ := ni.Addrs()
			for _, a := range addrs {
				ip, ipnet, err := net.ParseCIDR(a.String())
				if err != nil {
					continue
				}
				prefix, _ := ipnet.Mask.Size()
				family := "ipv4"
				if ip.To4() == nil {
					family = "ipv6"
				}
				iface.Addresses = append(iface.Addresses, Address{Family: family, Address: ip.String(), PrefixLen: prefix})
			}
		}
		if c, ok := counters[ni.Name]; ok {
			iface.RxBytes = c.RxBytes
			iface.TxBytes = c.TxBytes
		}
		for _, rt := range st.Routes {
			if rt.Device == ni.Name && (rt.Destination == "default" || rt.Destination == "0.0.0.0/0" || rt.Destination == "::/0") {
				iface.Default = true
				if st.DefaultGateway == "" && rt.Gateway != "" {
					st.DefaultGateway = rt.Gateway
				}
			}
		}
		if iface.Default {
			st.LinkUp = true
		}
		for _, a := range iface.Addresses {
			if a.Family == "ipv4" && !strings.HasPrefix(a.Address, "127.") && !strings.HasPrefix(a.Address, "169.254.") {
				if st.PrimaryIP == "" || (!iface.Virtual && !strings.HasPrefix(a.Address, "172.1")) {
					st.PrimaryIP = a.Address
				}
			}
		}
		st.Interfaces = append(st.Interfaces, iface)
	}

	st.DNS = readDNS()
	if s.client != nil {
		hctx, cancel := context.WithTimeout(ctx, 2e9)
		st.Helper = s.client.Available(hctx)
		cancel()
	}
	return st, nil
}

func (s *Service) ipRoutes(ctx context.Context) ([]Route, error) {
	if !s.runner.Available("ip") {
		return nil, errors.New("iproute2 unavailable")
	}
	res, err := s.runner.Run(ctx, "ip", "-j", "route", "show")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Dst     string `json:"dst"`
		Gateway string `json:"gateway"`
		Dev     string `json:"dev"`
		Protocol string `json:"protocol"`
		Metric  int    `json:"metric"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &raw); err != nil {
		return nil, err
	}
	out := make([]Route, 0, len(raw))
	for _, r := range raw {
		dst := r.Dst
		if dst == "" || dst == "0.0.0.0" || dst == "0.0.0.0/0" {
			dst = "default"
		}
		out = append(out, Route{
			Destination: dst, Gateway: r.Gateway, Device: r.Dev,
			Protocol: r.Protocol, Metric: r.Metric,
		})
	}
	return out, nil
}

func parseIPAddr(data string) map[string][]Address {
	var raw []struct {
		IfName   string `json:"ifname"`
		AddrInfo []struct {
			Family    string `json:"family"`
			Local     string `json:"local"`
			PrefixLen int    `json:"prefixlen"`
			Scope     string `json:"scope"`
		} `json:"addr_info"`
	}
	out := map[string][]Address{}
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return out
	}
	for _, i := range raw {
		for _, a := range i.AddrInfo {
			family := "ipv4"
			if a.Family == "inet6" {
				family = "ipv6"
			}
			out[i.IfName] = append(out[i.IfName], Address{
				Family: family, Address: a.Local, PrefixLen: a.PrefixLen, Scope: a.Scope,
			})
		}
	}
	return out
}

func ifaceState(ni net.Interface) string {
	if ni.Flags&net.FlagUp == 0 {
		return "down"
	}
	data, err := os.ReadFile("/sys/class/net/" + ni.Name + "/operstate")
	if err == nil {
		return strings.TrimSpace(string(data))
	}
	return "up"
}

func isVirtual(name string) bool {
	for _, p := range []string{"lo", "docker", "veth", "br-", "virbr", "tun", "tap", "wg", "zt", "tailscale"} {
		if name == p || strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// readDNS parses resolv.conf. systemd-resolved uses 127.0.0.53, which is
// reported as-is rather than resolved to upstream servers.
func readDNS() DNSConfig {
	cfg := DNSConfig{Source: "/etc/resolv.conf"}
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return cfg
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "nameserver":
			cfg.Servers = append(cfg.Servers, fields[1])
		case "search":
			cfg.Search = append(cfg.Search, fields[1:]...)
		case "domain":
			cfg.Search = append(cfg.Search, fields[1])
		}
	}
	return cfg
}

// Apply changes a network connection through the helper. Confirmation is
// mandatory so the dashboard cannot accidentally lose remote access.
func (s *Service) Apply(ctx context.Context, args privileged.NetworkApplyArgs) (privileged.NetworkApplyResult, error) {
	if !args.Confirm {
		return privileged.NetworkApplyResult{}, errors.New("explicit confirmation is required")
	}
	if s.client == nil {
		return privileged.NetworkApplyResult{}, privileged.ErrUnavailable
	}
	if !ifaceRe.MatchString(args.Interface) {
		return privileged.NetworkApplyResult{}, errors.New("invalid interface name")
	}
	return s.client.NetworkApply(ctx, args)
}

// Confirm finalizes a pending network change.
func (s *Service) Confirm(ctx context.Context, iface string) error {
	if !ifaceRe.MatchString(iface) {
		return errors.New("invalid interface name")
	}
	if s.client == nil {
		return privileged.ErrUnavailable
	}
	return s.client.NetworkConfirm(ctx, iface)
}

// Diagnose runs a bounded ping.
func (s *Service) Diagnose(ctx context.Context, target string, count int) (privileged.DiagnoseResult, error) {
	if s.client == nil {
		return privileged.DiagnoseResult{}, privileged.ErrUnavailable
	}
	return s.client.Diagnose(ctx, target, count)
}

var ifaceRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,15}$`)

// ValidInterfaceName is exposed for request validation.
func ValidInterfaceName(name string) bool { return ifaceRe.MatchString(name) }
