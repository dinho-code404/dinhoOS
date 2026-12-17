// Package privileged defines the protocol between DinhoOS Core (unprivileged)
// and the restricted DinhoOS helper (root).
//
// Security properties:
//   - a single JSON-over-unix-socket endpoint with a fixed operation registry
//   - the helper verifies peer credentials (UID/GID) via SO_PEERCRED
//   - no operation accepts a shell command or an executable path
//   - every operation validates its arguments against an allowlist
package privileged

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Operation names. Adding one requires a corresponding helper implementation.
const (
	OpPing           = "ping"
	OpServiceList    = "service.list"
	OpServiceStatus  = "service.status"
	OpServiceAction  = "service.action"
	OpPower          = "power.action"
	OpNetworkStatus  = "network.status"
	OpNetworkApply   = "network.apply"
	OpNetworkConfirm = "network.confirm"
	OpDiagnose       = "diagnose.ping"
	OpStorageSmart   = "storage.smart"
	OpStorageMount   = "storage.mount"
	OpStorageUnmount = "storage.unmount"
	OpUpdateCheck    = "update.check"
	OpUpdateApply    = "update.apply"
	OpJobGet         = "job.get"
	OpJobList        = "job.list"
	OpFirewallStatus = "firewall.status"
	OpSSHStatus      = "ssh.status"
)

// Request is one helper invocation.
type Request struct {
	Op        string          `json:"op"`
	Args      json.RawMessage `json:"args,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
}

// Error is a structured operation failure.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Response is the helper reply.
type Response struct {
	OK        bool            `json:"ok"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     *Error          `json:"error,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
}

// OpError is returned by the client for helper-level failures.
type OpError struct {
	Code    string
	Message string
}

func (e *OpError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// IsCode reports whether err is an OpError with the given code.
func IsCode(err error, code string) bool {
	var oe *OpError
	return errors.As(err, &oe) && oe.Code == code
}

// ServiceActionArgs identifies a systemd unit action.
type ServiceActionArgs struct {
	Name   string `json:"name"`
	Action string `json:"action"` // start | stop | restart | reload
}

// ServiceInfo is a systemd unit summary.
type ServiceInfo struct {
	Name        string `json:"name"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
	Enabled     string `json:"enabled,omitempty"`
}

// PowerArgs requests a delayed power action.
type PowerArgs struct {
	Action       string `json:"action"` // reboot | shutdown
	DelaySeconds int    `json:"delaySeconds"`
}

// SmartArgs requests SMART data for a block device.
type SmartArgs struct {
	Device string `json:"device"`
}

// MountArgs mounts a block device under the managed mount root.
type MountArgs struct {
	Device     string `json:"device"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype"`
}

// UnmountArgs unmounts a managed mount point.
type UnmountArgs struct {
	Mountpoint string `json:"mountpoint"`
}

// NetworkApplyArgs changes an existing NetworkManager connection.
type NetworkApplyArgs struct {
	Interface   string   `json:"interface"`
	Method      string   `json:"method"` // auto | manual
	Address     string   `json:"address,omitempty"`
	Gateway     string   `json:"gateway,omitempty"`
	DNS         []string `json:"dns,omitempty"`
	Connection  string   `json:"connection,omitempty"`
	Confirm     bool     `json:"confirm"` // caller acknowledges access risk
}

// NetworkApplyResult describes the rollback window.
type NetworkApplyResult struct {
	Applied     bool      `json:"applied"`
	RollbackAt  time.Time `json:"rollbackAt"`
	Message     string    `json:"message"`
	Interface   string    `json:"interface"`
	PreviousDNS []string  `json:"previousDns,omitempty"`
}

// DiagnoseArgs runs a bounded network reachability check.
type DiagnoseArgs struct {
	Target  string `json:"target"`
	Count   int    `json:"count"`
	Timeout int    `json:"timeoutSeconds"`
}

// DiagnoseResult is the outcome of a ping.
type DiagnoseResult struct {
	Target      string  `json:"target"`
	Reachable   bool    `json:"reachable"`
	PacketsSent int     `json:"packetsSent"`
	PacketsRecv int     `json:"packetsReceived"`
	PacketLoss  float64 `json:"packetLossPercent"`
	AvgLatency  float64 `json:"avgLatencyMs"`
	Output      string  `json:"output,omitempty"`
}

// Job is a long-running helper operation (package upgrades, etc.).
type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"` // running | success | failed
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	LogPath    string    `json:"logPath"`
	Error      string    `json:"error,omitempty"`
	Actor      string    `json:"actor,omitempty"`
}

// UpdateInfo is the package upgrade check result.
type UpdateInfo struct {
	CheckedAt      time.Time `json:"checkedAt"`
	Available      int       `json:"available"`
	Packages       []Package `json:"packages"`
	LastSync       string    `json:"lastSync,omitempty"`
	PacmanAvailable bool     `json:"pacmanAvailable"`
}

// Package is one upgradable package.
type Package struct {
	Name    string `json:"name"`
	Current string `json:"current"`
	New     string `json:"new"`
}

// FirewallStatus summarises nftables state.
type FirewallStatus struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Rules     int    `json:"rules"`
	Summary   string `json:"summary,omitempty"`
	Tables    int    `json:"tables"`
}

// SSHStatus summarises sshd configuration without exposing secrets.
type SSHStatus struct {
	Installed       bool   `json:"installed"`
	Active          bool   `json:"active"`
	PasswordAuth    bool   `json:"passwordAuth"`
	PermitRootLogin bool   `json:"permitRootLogin"`
	Port            int    `json:"port"`
	Error           string `json:"error,omitempty"`
}

// SmartAttribute is a parsed SMART attribute.
type SmartAttribute struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Value int    `json:"value"`
	Worst int    `json:"worst"`
	Thresh int   `json:"threshold"`
	Raw   string `json:"raw"`
	Failing bool `json:"failing"`
}

// SmartInfo is disk health information.
type SmartInfo struct {
	Device     string           `json:"device"`
	Available  bool             `json:"available"`
	Healthy    *bool            `json:"healthy"`
	Model      string           `json:"model,omitempty"`
	Serial     string           `json:"serial,omitempty"`
	Temperature int             `json:"temperatureC,omitempty"`
	PowerOnHours int64          `json:"powerOnHours,omitempty"`
	Attributes []SmartAttribute `json:"attributes,omitempty"`
	Error      string           `json:"error,omitempty"`
}
