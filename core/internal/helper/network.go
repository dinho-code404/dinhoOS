package helper

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
)

// NetworkManager applies NetworkManager changes with an automatic rollback
// window. If the administrator loses connectivity, the previous configuration
// is restored after rollbackDelay unless the dashboard confirms the change.
type NetworkManager struct {
	runner *platform.ExecRunner
	logger *slog.Logger
	mu     sync.Mutex
	pending map[string]*pendingChange
	delay  time.Duration
}

type pendingChange struct {
	iface    string
	conn     string
	prev     networkConfig
	timer    *time.Timer
	applied  time.Time
	rolledBack bool
}

type networkConfig struct {
	method    string
	addresses string
	gateway   string
	dns       string
}

// NewNetworkManager creates a manager with a 120 second rollback window.
func NewNetworkManager(runner *platform.ExecRunner, logger *slog.Logger) *NetworkManager {
	return &NetworkManager{
		runner: runner, logger: logger,
		pending: map[string]*pendingChange{},
		delay:   120 * time.Second,
	}
}

// SetRollbackDelay is used by tests.
func (n *NetworkManager) SetRollbackDelay(d time.Duration) { n.delay = d }

// Close cancels pending timers; configuration is left as applied because a
// helper exit is an explicit administrative state change boundary.
func (n *NetworkManager) Close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range n.pending {
		if p.timer != nil {
			p.timer.Stop()
		}
	}
}

// Apply modifies and reactivates a connection, scheduling rollback.
func (n *NetworkManager) Apply(ctx context.Context, args privileged.NetworkApplyArgs) (privileged.NetworkApplyResult, error) {
	if !args.Confirm {
		return privileged.NetworkApplyResult{}, &privileged.OpError{
			Code: "confirmation_required",
			Message: "network changes require explicit confirmation",
		}
	}
	if !ifaceRe.MatchString(args.Interface) {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_interface", Message: "invalid interface name"}
	}
	if args.Method != "auto" && args.Method != "manual" {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_method", Message: "method must be auto or manual"}
	}
	if args.Method == "manual" {
		if _, _, err := net.ParseCIDR(args.Address); err != nil {
			return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_address", Message: "address must be IPv4/IPv6 CIDR notation"}
		}
		if args.Gateway != "" && net.ParseIP(args.Gateway) == nil {
			return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_gateway", Message: "gateway must be an IP address"}
		}
	}
	for _, d := range args.DNS {
		if net.ParseIP(d) == nil {
			return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_dns", Message: "DNS servers must be IP addresses"}
		}
	}
	if len(args.DNS) > 3 {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "invalid_dns", Message: "at most three DNS servers are supported"}
	}

	devices, err := n.runner.Run(ctx, "nmcli", "-t", "-f", "DEVICE", "device", "status")
	if err != nil {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "network_unavailable", Message: "NetworkManager is not available"}
	}
	found := false
	for _, d := range strings.Split(devices.Stdout, "\n") {
		if strings.TrimSpace(d) == args.Interface {
			found = true
			break
		}
	}
	if !found {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "interface_not_found", Message: "interface does not exist"}
	}

	conn := args.Connection
	if conn == "" {
		res, err := n.runner.Run(ctx, "nmcli", "-t", "-f", "GENERAL.CONNECTION", "device", "show", args.Interface)
		if err != nil {
			return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "connection_not_found", Message: "could not determine the active connection"}
		}
		_, conn, _ = strings.Cut(res.Stdout, ":")
		conn = strings.TrimSpace(conn)
	}
	if conn == "" || conn == "--" || len(conn) > 128 {
		return privileged.NetworkApplyResult{}, &privileged.OpError{Code: "connection_not_found", Message: "interface has no active connection"}
	}

	// Snapshot the current configuration for rollback.
	prev, err := n.readConfig(ctx, conn)
	if err != nil {
		return privileged.NetworkApplyResult{}, err
	}
	// Anti-lockout guard: changing the interface that carries the default
	// route to a static address without a gateway is almost certainly a
	// mistake for a remotely managed server.
	if args.Method == "manual" && args.Gateway == "" && n.isDefaultRouteIface(ctx, args.Interface) {
		return privileged.NetworkApplyResult{}, &privileged.OpError{
			Code: "gateway_required",
			Message: "a static configuration on the default-route interface requires a gateway",
		}
	}

	if err := n.modify(ctx, conn, networkConfig{
		method: args.Method, addresses: args.Address, gateway: args.Gateway,
		dns: strings.Join(args.DNS, ","),
	}); err != nil {
		return privileged.NetworkApplyResult{}, err
	}
	if err := n.reactivate(ctx, conn); err != nil {
		// Best effort: restore immediately.
		_ = n.modify(context.Background(), conn, prev)
		_ = n.reactivate(context.Background(), conn)
		return privileged.NetworkApplyResult{}, err
	}

	n.mu.Lock()
	if old, ok := n.pending[args.Interface]; ok && old.timer != nil {
		old.timer.Stop()
	}
	p := &pendingChange{iface: args.Interface, conn: conn, prev: prev, applied: time.Now()}
	p.timer = time.AfterFunc(n.delay, func() {
		n.rollback(args.Interface)
	})
	n.pending[args.Interface] = p
	n.mu.Unlock()

	n.logger.Warn("network configuration changed", "interface", args.Interface, "connection", conn, "method", args.Method)

	return privileged.NetworkApplyResult{
		Applied:    true,
		RollbackAt: time.Now().Add(n.delay).UTC(),
		Interface:  args.Interface,
		Message:    fmt.Sprintf("Configuration applied. It will roll back automatically in %s unless confirmed.", n.delay),
		PreviousDNS: splitCSV(prev.dns),
	}, nil
}

// Confirm cancels the automatic rollback.
func (n *NetworkManager) Confirm(iface string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	p, ok := n.pending[iface]
	if !ok {
		return &privileged.OpError{Code: "no_pending_change", Message: "no pending network change for this interface"}
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	delete(n.pending, iface)
	n.logger.Info("network change confirmed", "interface", iface)
	return nil
}

func (n *NetworkManager) rollback(iface string) {
	n.mu.Lock()
	p, ok := n.pending[iface]
	if !ok {
		n.mu.Unlock()
		return
	}
	delete(n.pending, iface)
	n.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	n.logger.Warn("rolling back unconfirmed network change", "interface", iface, "connection", p.conn)
	if err := n.modify(ctx, p.conn, p.prev); err != nil {
		n.logger.Error("network rollback modify failed", "error", err)
		return
	}
	if err := n.reactivate(ctx, p.conn); err != nil {
		n.logger.Error("network rollback reactivate failed", "error", err)
	}
}

func (n *NetworkManager) readConfig(ctx context.Context, conn string) (networkConfig, error) {
	res, err := n.runner.Run(ctx, "nmcli", "-g", "ipv4.method,ipv4.addresses,ipv4.gateway,ipv4.dns", "connection", "show", conn)
	if err != nil {
		return networkConfig{}, &privileged.OpError{Code: "connection_read_failed", Message: "could not read connection settings"}
	}
	lines := strings.Split(res.Stdout, "\n")
	for len(lines) < 4 {
		lines = append(lines, "")
	}
	return networkConfig{
		method: strings.TrimSpace(lines[0]), addresses: strings.TrimSpace(lines[1]),
		gateway: strings.TrimSpace(lines[2]), dns: strings.TrimSpace(lines[3]),
	}, nil
}

func (n *NetworkManager) modify(ctx context.Context, conn string, cfg networkConfig) error {
	if conn == "" || strings.HasPrefix(conn, "-") {
		return &privileged.OpError{Code: "invalid_connection", Message: "invalid connection name"}
	}
	method := cfg.method
	if method == "" {
		method = "auto"
	}
	res, err := n.runner.Run(ctx, "nmcli", "connection", "modify", conn,
		"ipv4.method", method,
		"ipv4.addresses", cfg.addresses,
		"ipv4.gateway", cfg.gateway,
		"ipv4.dns", cfg.dns)
	if err != nil {
		return &privileged.OpError{Code: "network_apply_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	return nil
}

func (n *NetworkManager) reactivate(ctx context.Context, conn string) error {
	// Use a detached context: bring the connection up even if the original
	// request context is cancelled by the connection dropping.
	reactCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	res, err := n.runner.Run(reactCtx, "nmcli", "connection", "up", conn)
	if err != nil {
		return &privileged.OpError{Code: "network_activate_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	return nil
}

func (n *NetworkManager) isDefaultRouteIface(ctx context.Context, iface string) bool {
	res, err := n.runner.Run(ctx, "nmcli", "-t", "-f", "IP4.GATEWAY", "device", "show", iface)
	if err != nil {
		return false
	}
	_, gw, _ := strings.Cut(res.Stdout, ":")
	return strings.TrimSpace(gw) != ""
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
