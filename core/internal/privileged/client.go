package privileged

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// Client calls the privileged helper over a unix socket.
type Client struct {
	http *http.Client
	path string
}

// NewClient creates a client for socketPath. A missing helper is not an error
// at construction time: administrative read paths still work without it and
// callers receive ErrUnavailable for privileged operations.
func NewClient(socketPath string) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	return &Client{
		http: &http.Client{Transport: tr},
		path: socketPath,
	}
}

// ErrUnavailable indicates the helper is not reachable.
var ErrUnavailable = errors.New("privileged helper unavailable")

// Available reports whether the helper socket answers a ping.
func (c *Client) Available(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := c.Call(ctx, OpPing, nil, nil)
	return err == nil
}

// Call invokes an operation and decodes its data into out (if non-nil).
func (c *Client) Call(ctx context.Context, op string, args any, out any) error {
	req := Request{Op: op}
	if args != nil {
		raw, err := json.Marshal(args)
		if err != nil {
			return fmt.Errorf("encode helper args: %w", err)
		}
		req.Args = raw
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode helper request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/call", bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: timed out", ErrUnavailable)
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("read helper response: %w", err)
	}
	var hr Response
	if err := json.Unmarshal(raw, &hr); err != nil {
		return fmt.Errorf("decode helper response: %w", err)
	}
	if !hr.OK {
		if hr.Error == nil {
			return &OpError{Code: "helper_error", Message: "helper returned an unspecified error"}
		}
		return &OpError{Code: hr.Error.Code, Message: hr.Error.Message}
	}
	if out != nil && len(hr.Data) > 0 {
		if err := json.Unmarshal(hr.Data, out); err != nil {
			return fmt.Errorf("decode helper data: %w", err)
		}
	}
	return nil
}

// ServiceAction performs a systemd action through the helper.
func (c *Client) ServiceAction(ctx context.Context, name, action string) error {
	return c.Call(ctx, OpServiceAction, ServiceActionArgs{Name: name, Action: action}, nil)
}

// Power schedules a reboot or shutdown.
func (c *Client) Power(ctx context.Context, action string, delaySeconds int) error {
	return c.Call(ctx, OpPower, PowerArgs{Action: action, DelaySeconds: delaySeconds}, nil)
}

// UpdateCheck returns available package upgrades.
func (c *Client) UpdateCheck(ctx context.Context) (UpdateInfo, error) {
	var info UpdateInfo
	err := c.Call(ctx, OpUpdateCheck, nil, &info)
	return info, err
}

// UpdateApply starts an asynchronous full system upgrade.
func (c *Client) UpdateApply(ctx context.Context, actor string) (Job, error) {
	var job Job
	err := c.Call(ctx, OpUpdateApply, map[string]string{"actor": actor}, &job)
	return job, err
}

// Job returns one job by ID.
func (c *Client) Job(ctx context.Context, id string) (Job, error) {
	var job Job
	err := c.Call(ctx, OpJobGet, map[string]string{"id": id}, &job)
	return job, err
}

// FirewallStatus returns nftables status.
func (c *Client) FirewallStatus(ctx context.Context) (FirewallStatus, error) {
	var st FirewallStatus
	err := c.Call(ctx, OpFirewallStatus, nil, &st)
	return st, err
}

// SSHStatus returns sshd status.
func (c *Client) SSHStatus(ctx context.Context) (SSHStatus, error) {
	var st SSHStatus
	err := c.Call(ctx, OpSSHStatus, nil, &st)
	return st, err
}

// Smart returns disk health for a device path.
func (c *Client) Smart(ctx context.Context, device string) (SmartInfo, error) {
	var info SmartInfo
	err := c.Call(ctx, OpStorageSmart, SmartArgs{Device: device}, &info)
	return info, err
}

// Mount mounts a block device.
func (c *Client) Mount(ctx context.Context, device, mountpoint, fstype string) error {
	return c.Call(ctx, OpStorageMount, MountArgs{Device: device, Mountpoint: mountpoint, FSType: fstype}, nil)
}

// Unmount unmounts a managed mount point.
func (c *Client) Unmount(ctx context.Context, mountpoint string) error {
	return c.Call(ctx, OpStorageUnmount, UnmountArgs{Mountpoint: mountpoint}, nil)
}

// NetworkApply applies a network change and returns the rollback deadline.
func (c *Client) NetworkApply(ctx context.Context, args NetworkApplyArgs) (NetworkApplyResult, error) {
	var res NetworkApplyResult
	err := c.Call(ctx, OpNetworkApply, args, &res)
	return res, err
}

// NetworkConfirm cancels the pending network rollback.
func (c *Client) NetworkConfirm(ctx context.Context, iface string) error {
	return c.Call(ctx, OpNetworkConfirm, map[string]string{"interface": iface}, nil)
}

// Diagnose runs a bounded ping through the helper.
func (c *Client) Diagnose(ctx context.Context, target string, count int) (DiagnoseResult, error) {
	var res DiagnoseResult
	err := c.Call(ctx, OpDiagnose, DiagnoseArgs{Target: target, Count: count, Timeout: 5}, &res)
	return res, err
}
