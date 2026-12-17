package helper

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"syscall"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
)

// serviceAllowlist defines exactly which units may be controlled and which
// actions are safe. Listing and status are available for all units.
var serviceAllowlist = map[string]map[string]bool{
	"dinhoos-core":      {"restart": true},
	"dinhoos-web":       {"restart": true, "reload": true},
	"dinhoos-discovery": {"restart": true},
	"dinhoos-helper":    {"restart": true},
	"docker":            {"start": true, "stop": true, "restart": true, "reload": true},
	"caddy":             {"start": true, "stop": true, "restart": true, "reload": true},
	"sshd":              {"start": true, "restart": true, "reload": true},
	"NetworkManager":    {"start": true, "restart": true, "reload": true},
	"nftables":          {"start": true, "stop": true, "restart": true, "reload": true},
}

var unitRe = regexp.MustCompile(`^[A-Za-z0-9@:_.-]{1,128}$`)

func (s *Server) opServiceList(ctx context.Context) (json.RawMessage, error) {
	res, err := s.runner.Run(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "--no-pager", "--plain")
	if err != nil && res.Stdout == "" {
		return nil, fmt.Errorf("systemctl list-units: %w", err)
	}
	enabled := map[string]string{}
	if res2, err := s.runner.Run(ctx, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--no-pager", "--plain"); err == nil {
		for _, line := range strings.Split(res2.Stdout, "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				enabled[strings.TrimSuffix(f[0], ".service")] = f[1]
			}
		}
	}
	units := []privileged.ServiceInfo{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(fields[0], "● "), ".service")
		si := privileged.ServiceInfo{
			Name:        name,
			Load:        fields[1],
			Active:      fields[2],
			Sub:         fields[3],
			Description: strings.Join(fields[4:], " "),
			Enabled:     enabled[name],
		}
		units = append(units, si)
	}
	return json.Marshal(units)
}

func (s *Server) opServiceStatus(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(args.Name, ".service")
	if !unitRe.MatchString(name) {
		return nil, &privileged.OpError{Code: "invalid_unit", Message: "invalid unit name"}
	}
	res, err := s.runner.Run(ctx, "systemctl", "show", name,
		"--property=Id,LoadState,ActiveState,SubState,Description,UnitFileState", "--no-pager")
	if err != nil {
		return nil, fmt.Errorf("systemctl show: %w", err)
	}
	out := privileged.ServiceInfo{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "Id":
			out.Name = strings.TrimSuffix(v, ".service")
		case "LoadState":
			out.Load = v
		case "ActiveState":
			out.Active = v
		case "SubState":
			out.Sub = v
		case "Description":
			out.Description = v
		case "UnitFileState":
			out.Enabled = v
		}
	}
	return json.Marshal(out)
}

func (s *Server) opServiceAction(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.ServiceActionArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(args.Name, ".service")
	if !unitRe.MatchString(name) {
		return nil, &privileged.OpError{Code: "invalid_unit", Message: "invalid unit name"}
	}
	allowed, ok := serviceAllowlist[name]
	if !ok {
		return nil, &privileged.OpError{Code: "unit_not_manageable", Message: "unit is not on the management allowlist"}
	}
	if !allowed[args.Action] {
		return nil, &privileged.OpError{Code: "action_not_allowed", Message: "action is not permitted for this unit"}
	}
	res, err := s.runner.Run(ctx, "systemctl", args.Action, name)
	if err != nil {
		return nil, &privileged.OpError{Code: "service_action_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	return json.Marshal(map[string]any{"name": name, "action": args.Action, "status": "ok"})
}

func (s *Server) opPower(ctx context.Context, raw json.RawMessage, actor string) (json.RawMessage, error) {
	var args privileged.PowerArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Action != "reboot" && args.Action != "shutdown" {
		return nil, &privileged.OpError{Code: "invalid_action", Message: "action must be reboot or shutdown"}
	}
	if args.DelaySeconds < 0 || args.DelaySeconds > 600 {
		return nil, &privileged.OpError{Code: "invalid_delay", Message: "delay must be between 0 and 600 seconds"}
	}
	flag := "-r"
	if args.Action == "shutdown" {
		flag = "-h"
	}
	delay := "now"
	if args.DelaySeconds > 0 {
		delay = fmt.Sprintf("+%d", args.DelaySeconds)
	}
	res, err := s.runner.Run(ctx, "shutdown", flag, delay)
	if err != nil {
		return nil, &privileged.OpError{Code: "power_action_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	s.logger.Warn("power action requested", "action", args.Action, "delay", args.DelaySeconds, "actor", sanitizeActor(actor))
	return json.Marshal(map[string]any{"action": args.Action, "delaySeconds": args.DelaySeconds})
}

var (
	ifaceRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,15}$`)
	ipRe    = regexp.MustCompile(`^[0-9a-fA-F:.]+$`)
)

func (s *Server) opNetworkStatus(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Interface string `json:"interface"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeArgs(raw, &args); err != nil {
			return nil, err
		}
	}
	if args.Interface != "" && !ifaceRe.MatchString(args.Interface) {
		return nil, &privileged.OpError{Code: "invalid_interface", Message: "invalid interface name"}
	}
	status, err := s.runner.Run(ctx, "nmcli", "-j", "device", "status")
	if err != nil {
		return nil, &privileged.OpError{Code: "network_unavailable", Message: "NetworkManager is not available"}
	}
	payload := map[string]json.RawMessage{"devices": json.RawMessage(status.Stdout)}
	if args.Interface != "" {
		detail, err := s.runner.Run(ctx, "nmcli", "-j", "device", "show", args.Interface)
		if err != nil {
			return nil, &privileged.OpError{Code: "network_unavailable", Message: strings.TrimSpace(detail.Stderr)}
		}
		payload["detail"] = json.RawMessage(detail.Stdout)
	}
	return json.Marshal(payload)
}

func (s *Server) opNetworkApply(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.NetworkApplyArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	res, err := s.nm.Apply(ctx, args)
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

func (s *Server) opNetworkConfirm(raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Interface string `json:"interface"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if !ifaceRe.MatchString(args.Interface) {
		return nil, &privileged.OpError{Code: "invalid_interface", Message: "invalid interface name"}
	}
	if err := s.nm.Confirm(args.Interface); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"confirmed": true, "interface": args.Interface})
}

func (s *Server) opDiagnose(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.DiagnoseArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if !validPingTarget(args.Target) {
		return nil, &privileged.OpError{Code: "invalid_target", Message: "target must be a hostname or IP address"}
	}
	count := args.Count
	if count < 1 || count > 10 {
		count = 3
	}
	res, runErr := s.runner.Run(ctx, "ping", "-c", strconv.Itoa(count), "-W", "5", args.Target)
	out := privileged.DiagnoseResult{Target: args.Target, PacketsSent: count}
	out.PacketsRecv, out.PacketLoss = parsePingSummary(res.Stdout)
	out.AvgLatency = parsePingAvg(res.Stdout)
	out.Reachable = runErr == nil && out.PacketsRecv > 0
	out.Output = truncateString(strings.TrimSpace(res.Stdout+"\n"+res.Stderr), 2000)
	return json.Marshal(out)
}

func validPingTarget(t string) bool {
	if t == "" || len(t) > 253 {
		return false
	}
	if ip := net.ParseIP(t); ip != nil {
		return true
	}
	for _, r := range t {
		if !(r == '.' || r == '-' || r == '_' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return !strings.HasPrefix(t, "-")
}

func parsePingSummary(out string) (recv int, loss float64) {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "packets transmitted") {
			continue
		}
		fields := strings.Fields(line)
		for i, f := range fields {
			if f == "received" && i > 0 {
				recv, _ = strconv.Atoi(fields[i-1])
			}
		}
		if i := strings.Index(line, "packet loss"); i > 0 {
			start := strings.LastIndex(line[:i], " ")
			lv := strings.TrimSpace(strings.TrimSuffix(line[start:i], "%"))
			loss, _ = strconv.ParseFloat(strings.TrimSuffix(lv, "%"), 64)
		}
	}
	return recv, loss
}

func parsePingAvg(out string) float64 {
	i := strings.Index(out, "min/avg/max")
	if i < 0 {
		return 0
	}
	part := out[i:]
	sl := strings.Index(part, "= ")
	if sl < 0 {
		return 0
	}
	vals := strings.Split(strings.SplitN(part[sl+2:], " ", 2)[0], "/")
	if len(vals) < 2 {
		return 0
	}
	v, _ := strconv.ParseFloat(vals[1], 64)
	return platform.Round1(v)
}

var (
	deviceRe    = regexp.MustCompile(`^/dev/[A-Za-z0-9._+-]{1,64}$`)
	fsTypeAllow = map[string]bool{"ext4": true, "ext3": true, "xfs": true, "btrfs": true, "vfat": true, "exfat": true, "ntfs3": true, "f2fs": true}
	mountRoot   = "/mnt/dinhoos"
)

func (s *Server) opMount(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.MountArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if !deviceRe.MatchString(args.Device) {
		return nil, &privileged.OpError{Code: "invalid_device", Message: "invalid device path"}
	}
	st, err := os.Stat(args.Device)
	if err != nil {
		return nil, &privileged.OpError{Code: "device_not_found", Message: "device does not exist"}
	}
	if st.Mode()&os.ModeDevice == 0 {
		return nil, &privileged.OpError{Code: "not_a_block_device", Message: "path is not a block device"}
	}
	if !fsTypeAllow[args.FSType] {
		return nil, &privileged.OpError{Code: "unsupported_filesystem", Message: "filesystem type is not supported"}
	}
	mp, err := sanitizeMountpoint(args.Mountpoint)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(mp, 0o755); err != nil {
		return nil, &privileged.OpError{Code: "mountpoint_error", Message: "cannot create mount point"}
	}
	if isMounted(mp) {
		return nil, &privileged.OpError{Code: "already_mounted", Message: "mount point is already in use"}
	}
	res, err := s.runner.Run(ctx, "mount", "-t", args.FSType, "-o", "nosuid,nodev", args.Device, mp)
	if err != nil {
		return nil, &privileged.OpError{Code: "mount_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	return json.Marshal(map[string]any{"mounted": true, "device": args.Device, "mountpoint": mp})
}

func (s *Server) opUnmount(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.UnmountArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	mp, err := sanitizeMountpoint(args.Mountpoint)
	if err != nil {
		return nil, err
	}
	if !isMounted(mp) {
		return nil, &privileged.OpError{Code: "not_mounted", Message: "path is not a managed mount point"}
	}
	res, err := s.runner.Run(ctx, "umount", mp)
	if err != nil {
		return nil, &privileged.OpError{Code: "unmount_failed", Message: strings.TrimSpace(res.Stderr)}
	}
	return json.Marshal(map[string]any{"unmounted": true, "mountpoint": mp})
}

func sanitizeMountpoint(p string) (string, error) {
	clean := filepath.Clean(p)
	if clean != p || !filepath.IsAbs(clean) {
		return "", &privileged.OpError{Code: "invalid_mountpoint", Message: "mount point must be an absolute clean path"}
	}
	if !strings.HasPrefix(clean, mountRoot+"/") {
		return "", &privileged.OpError{Code: "mountpoint_not_allowed", Message: "mount point must be under " + mountRoot}
	}
	if strings.Contains(clean, "..") {
		return "", &privileged.OpError{Code: "invalid_mountpoint", Message: "invalid mount point"}
	}
	// Reject symlinked mount points to avoid escaping the managed root.
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != clean {
		return "", &privileged.OpError{Code: "invalid_mountpoint", Message: "mount point must not traverse symlinks"}
	} else if err != nil && !os.IsNotExist(err) {
		return "", &privileged.OpError{Code: "invalid_mountpoint", Message: "cannot validate mount point"}
	}
	return clean, nil
}

func isMounted(path string) bool {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && fields[4] == path {
			return true
		}
	}
	return false
}

func (s *Server) opSmart(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args privileged.SmartArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if !deviceRe.MatchString(args.Device) {
		return nil, &privileged.OpError{Code: "invalid_device", Message: "invalid device path"}
	}
	st, err := os.Stat(args.Device)
	if err != nil || st.Mode()&os.ModeDevice == 0 {
		return nil, &privileged.OpError{Code: "device_not_found", Message: "block device not found"}
	}
	info := privileged.SmartInfo{Device: args.Device}
	res, err := s.runner.Run(ctx, "smartctl", "-a", "-j", args.Device)
	if err != nil && res.Stdout == "" {
		info.Error = "smartctl is unavailable or the device does not support SMART"
		return json.Marshal(info)
	}
	var payload struct {
		SmartStatus struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
		ModelName   string `json:"model_name"`
		Serial      string `json:"serial_number"`
		Temperature struct {
			Current int `json:"current"`
		} `json:"temperature"`
		PowerOn struct {
			Hours int64 `json:"hours"`
		} `json:"power_on_time"`
		ATAAttributes struct {
			Table []struct {
				ID    int    `json:"id"`
				Name  string `json:"name"`
				Value int    `json:"value"`
				Worst int    `json:"worst"`
				Thresh int   `json:"thresh"`
				WhenFailed string `json:"when_failed"`
				Raw   struct {
					Value  int64  `json:"value"`
					String string `json:"string"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		NVMe struct {
			Temperature int   `json:"temperature"`
			PowerOnHours int64 `json:"power_on_hours"`
		} `json:"nvme_smart_health_information_log"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &payload); err != nil {
		info.Error = "could not parse SMART output"
		return json.Marshal(info)
	}
	info.Available = true
	info.Healthy = payload.SmartStatus.Passed
	info.Model = payload.ModelName
	info.Serial = payload.Serial
	info.Temperature = payload.Temperature.Current
	if info.Temperature == 0 {
		info.Temperature = payload.NVMe.Temperature
	}
	info.PowerOnHours = payload.PowerOn.Hours
	if info.PowerOnHours == 0 {
		info.PowerOnHours = payload.NVMe.PowerOnHours
	}
	for _, a := range payload.ATAAttributes.Table {
		info.Attributes = append(info.Attributes, privileged.SmartAttribute{
			ID: a.ID, Name: a.Name, Value: a.Value, Worst: a.Worst,
			Thresh: a.Thresh, Raw: a.Raw.String, Failing: a.WhenFailed != "",
		})
	}
	return json.Marshal(info)
}

var updateLineRe = regexp.MustCompile(`^(\S+)\s+(\S+)\s+->\s+(\S+)$`)

func (s *Server) opUpdateCheck(ctx context.Context) (json.RawMessage, error) {
	info := privileged.UpdateInfo{CheckedAt: time.Now().UTC()}
	var stdout string
	if s.runner.Available("checkupdates") {
		info.PacmanAvailable = true
		res, err := s.runner.Run(ctx, "checkupdates")
		if err == nil || res.Stdout != "" {
			stdout = res.Stdout
		}
	}
	if stdout == "" && s.runner.Available("pacman") {
		info.PacmanAvailable = true
		res, _ := s.runner.Run(ctx, "pacman", "-Qu")
		stdout = res.Stdout
	}
	for _, line := range strings.Split(stdout, "\n") {
		m := updateLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) == 4 {
			info.Packages = append(info.Packages, privileged.Package{Name: m[1], Current: m[2], New: m[3]})
		}
	}
	info.Available = len(info.Packages)
	if st, err := os.Stat("/var/lib/pacman/sync"); err == nil {
		info.LastSync = st.ModTime().UTC().Format(time.RFC3339)
	}
	return json.Marshal(info)
}

func (s *Server) opUpdateApply(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		Actor string `json:"actor"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args) // actor is informational only
	}
	if !s.runner.Available("pacman") {
		return nil, &privileged.OpError{Code: "pacman_unavailable", Message: "pacman is not available"}
	}
	job, err := s.jobs.Start("os-update", sanitizeActor(args.Actor), func(jobCtx context.Context, logw *os.File) error {
		// Snapshot package list and configuration before upgrading.
		if err := writePackageSnapshot(jobCtx, s.runner, s.cfg.UpdateDir); err != nil {
			fmt.Fprintf(logw, "warning: package snapshot failed: %v\n", err)
		}
		if err := snapshotEtc(s.cfg.UpdateDir); err != nil {
			fmt.Fprintf(logw, "warning: /etc snapshot failed: %v\n", err)
		}
		fmt.Fprintln(logw, "==> Running pacman -Syu --noconfirm")
		res, err := s.runner.Stream(jobCtx, logw, "pacman", "-Syu", "--noconfirm")
		if err != nil {
			fmt.Fprintf(logw, "==> Upgrade failed (exit %d)\n", res.ExitCode)
			return fmt.Errorf("pacman exited with code %d", res.ExitCode)
		}
		fmt.Fprintln(logw, "==> Upgrade complete")
		return nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(job)
}

func (s *Server) opJobGet(raw json.RawMessage) (json.RawMessage, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	job, ok := s.jobs.Get(args.ID)
	if !ok {
		return nil, &privileged.OpError{Code: "job_not_found", Message: "job not found"}
	}
	return json.Marshal(job)
}

func (s *Server) opFirewallStatus(ctx context.Context) (json.RawMessage, error) {
	st := privileged.FirewallStatus{}
	if !s.runner.Available("nft") {
		return json.Marshal(st)
	}
	st.Available = true
	res, err := s.runner.Run(ctx, "nft", "-j", "list", "ruleset")
	if err == nil {
		var payload struct {
			Nftables []map[string]json.RawMessage `json:"nftables"`
		}
		if json.Unmarshal([]byte(res.Stdout), &payload) == nil {
			for _, item := range payload.Nftables {
				if _, ok := item["rule"]; ok {
					st.Rules++
				}
				if _, ok := item["table"]; ok {
					st.Tables++
				}
			}
			st.Summary = fmt.Sprintf("%d tables, %d rules", st.Tables, st.Rules)
		}
	}
	if active, err := s.runner.Run(ctx, "systemctl", "is-active", "nftables"); err == nil {
		st.Enabled = strings.TrimSpace(active.Stdout) == "active"
	}
	return json.Marshal(st)
}

func (s *Server) opSSHStatus(ctx context.Context) (json.RawMessage, error) {
	st := privileged.SSHStatus{Port: 22}
	if !s.runner.Available("sshd") {
		return json.Marshal(st)
	}
	st.Installed = true
	if active, err := s.runner.Run(ctx, "systemctl", "is-active", "sshd"); err == nil {
		st.Active = strings.TrimSpace(active.Stdout) == "active"
	}
	res, err := s.runner.Run(ctx, "sshd", "-T")
	if err != nil {
		st.Error = "sshd configuration could not be read"
		return json.Marshal(st)
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		k, v, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch k {
		case "passwordauthentication":
			st.PasswordAuth = v == "yes"
		case "permitrootlogin":
			st.PermitRootLogin = v != "no"
		case "port":
			if p, err := strconv.Atoi(v); err == nil {
				st.Port = p
			}
		}
	}
	return json.Marshal(st)
}

func sanitizeActor(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		s = s[:64]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '@' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

var _ = syscall.Getpid
