// Package storage exposes block devices, mounts and SMART health.
//
// Destructive operations (format, partition, RAID) are intentionally not
// implemented. Mounting is restricted to a managed directory by the helper.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
)

// Device is a block device tree node from lsblk.
type Device struct {
	Name         string   `json:"name"`
	KName        string   `json:"kname"`
	Path         string   `json:"path"`
	Type         string   `json:"type"`
	SizeBytes    uint64   `json:"sizeBytes"`
	Model        string   `json:"model,omitempty"`
	Serial       string   `json:"serial,omitempty"`
	Transport    string   `json:"transport,omitempty"`
	Rotational   bool     `json:"rotational"`
	Mountpoint   string   `json:"mountpoint,omitempty"`
	FSType       string   `json:"fstype,omitempty"`
	UUID         string   `json:"uuid,omitempty"`
	Label        string   `json:"label,omitempty"`
	PartUUID     string   `json:"partuuid,omitempty"`
	FSUsedBytes  uint64   `json:"fsUsedBytes,omitempty"`
	FSUsePercent float64  `json:"fsUsePercent,omitempty"`
	Children     []Device `json:"children,omitempty"`
}

// Mount is an active filesystem mount.
type Mount struct {
	Target      string  `json:"target"`
	Source      string  `json:"source"`
	FSType      string  `json:"fstype"`
	Options     string  `json:"options"`
	SizeBytes   uint64  `json:"sizeBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	AvailBytes  uint64  `json:"availBytes"`
	UsePercent  float64 `json:"usePercent"`
	Managed     bool    `json:"managed"`
}

// Service provides storage inspection.
type Service struct {
	runner *platform.ExecRunner
	client *privileged.Client
	logger *slog.Logger
}

// New creates the storage service.
func New(runner *platform.ExecRunner, client *privileged.Client, logger *slog.Logger) *Service {
	return &Service{runner: runner, client: client, logger: logger}
}

// SupportedFilesystems lists filesystem types the helper may mount.
func SupportedFilesystems() []string {
	return []string{"ext4", "ext3", "xfs", "btrfs", "vfat", "exfat", "ntfs3", "f2fs"}
}

// Disks returns the full block device tree.
func (s *Service) Disks(ctx context.Context) ([]Device, error) {
	if !s.runner.Available("lsblk") {
		return nil, errors.New("lsblk is not available")
	}
	res, err := s.runner.Run(ctx, "lsblk", "--json", "--bytes", "--paths",
		"-o", "NAME,KNAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,MOUNTPOINT,FSTYPE,UUID,LABEL,PARTUUID,FSUSED,FSUSE%")
	if err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	var payload struct {
		BlockDevices []rawDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &payload); err != nil {
		return nil, fmt.Errorf("parse lsblk: %w", err)
	}
	out := make([]Device, 0, len(payload.BlockDevices))
	for _, d := range payload.BlockDevices {
		out = append(out, d.toDevice(false))
	}
	return out, nil
}

type rawDevice struct {
	Name       string          `json:"name"`
	KName      string          `json:"kname"`
	Path       string          `json:"path"`
	Type       string          `json:"type"`
	Size       flexibleNumber  `json:"size"`
	Model      string          `json:"model"`
	Serial     string          `json:"serial"`
	Tran       string          `json:"tran"`
	Rota       flexibleBool    `json:"rota"`
	Mountpoint string          `json:"mountpoint"`
	FSType     string          `json:"fstype"`
	UUID       string          `json:"uuid"`
	Label      string          `json:"label"`
	PartUUID   string          `json:"partuuid"`
	FSUsed     flexibleNumber  `json:"fsused"`
	FSUsePct   flexibleString  `json:"fsuse%"`
	Children   []rawDevice     `json:"children"`
}

func (r rawDevice) toDevice(nested bool) Device {
	d := Device{
		Name: r.Name, KName: r.KName, Path: r.Path, Type: r.Type,
		SizeBytes: uint64(r.Size), Model: strings.TrimSpace(r.Model),
		Serial: strings.TrimSpace(r.Serial), Transport: r.Tran,
		Rotational: bool(r.Rota), Mountpoint: r.Mountpoint, FSType: r.FSType,
		UUID: r.UUID, Label: r.Label, PartUUID: r.PartUUID,
		FSUsedBytes: uint64(r.FSUsed), FSUsePercent: parsePercent(string(r.FSUsePct)),
	}
	for _, c := range r.Children {
		d.Children = append(d.Children, c.toDevice(true))
	}
	return d
}

// Mounts returns active mounts from findmnt.
func (s *Service) Mounts(ctx context.Context) ([]Mount, error) {
	if !s.runner.Available("findmnt") {
		return nil, errors.New("findmnt is not available")
	}
	res, err := s.runner.Run(ctx, "findmnt", "--json", "--bytes",
		"-o", "TARGET,SOURCE,FSTYPE,OPTIONS,SIZE,USED,AVAIL,USE%")
	if err != nil {
		return nil, fmt.Errorf("findmnt: %w", err)
	}
	var payload struct {
		Filesystems []map[string]any `json:"filesystems"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &payload); err != nil {
		return nil, fmt.Errorf("parse findmnt: %w", err)
	}
	mounts := make([]Mount, 0, len(payload.Filesystems))
	for _, f := range payload.Filesystems {
		m := Mount{
			Target: str(f["target"]), Source: str(f["source"]), FSType: str(f["fstype"]),
			Options: str(f["options"]),
			SizeBytes: num(f["size"]), UsedBytes: num(f["used"]), AvailBytes: num(f["avail"]),
			UsePercent: parsePercent(str(f["use%"])),
		}
		m.Managed = strings.HasPrefix(m.Target, "/mnt/dinhoos/")
		mounts = append(mounts, m)
	}
	return mounts, nil
}

// Smart returns disk health via the helper.
func (s *Service) Smart(ctx context.Context, device string) (privileged.SmartInfo, error) {
	if !devicePathRe.MatchString(device) {
		return privileged.SmartInfo{}, errors.New("invalid device path")
	}
	if s.client == nil {
		return privileged.SmartInfo{}, privileged.ErrUnavailable
	}
	return s.client.Smart(ctx, device)
}

var devicePathRe = regexp.MustCompile(`^/dev/[A-Za-z0-9._+-]{1,64}$`)

// Mount attaches a block device. The device must be present in lsblk and the
// mount point must live under /mnt/dinhoos.
func (s *Service) Mount(ctx context.Context, device, mountpoint, fstype string) error {
	if s.client == nil {
		return privileged.ErrUnavailable
	}
	disks, err := s.Disks(ctx)
	if err != nil {
		return err
	}
	if !deviceKnown(disks, device) {
		return errors.New("device is not a known block device")
	}
	return s.client.Mount(ctx, device, mountpoint, fstype)
}

// Unmount detaches a managed mount point.
func (s *Service) Unmount(ctx context.Context, mountpoint string) error {
	if s.client == nil {
		return privileged.ErrUnavailable
	}
	clean := filepath.Clean(mountpoint)
	if !strings.HasPrefix(clean, "/mnt/dinhoos/") {
		return errors.New("only mount points under /mnt/dinhoos can be unmounted")
	}
	mounts, err := s.Mounts(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, m := range mounts {
		if m.Target == clean {
			found = true
			break
		}
	}
	if !found {
		return errors.New("path is not a mounted filesystem")
	}
	return s.client.Unmount(ctx, clean)
}

func deviceKnown(devices []Device, path string) bool {
	for _, d := range devices {
		if d.Path == path {
			return true
		}
		if deviceKnown(d.Children, path) {
			return true
		}
	}
	return false
}

// OSDisks returns only physical disks and their partitions.
func OSDisks(devices []Device) []Device {
	out := make([]Device, 0, len(devices))
	for _, d := range devices {
		switch d.Type {
		case "loop", "rom", "zram":
			continue
		}
		out = append(out, d)
	}
	return out
}

type flexibleNumber uint64

func (f *flexibleNumber) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	var n uint64
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
		*f = 0
		return nil
	}
	*f = flexibleNumber(n)
	return nil
}

type flexibleBool bool

func (f *flexibleBool) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	*f = flexibleBool(s == "1" || s == "true")
	return nil
}

type flexibleString string

func (f *flexibleString) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	*f = flexibleString(s)
	return nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return fmt.Sprintf("%.0f", t)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", t)
	}
}

func num(v any) uint64 {
	switch t := v.(type) {
	case float64:
		if t < 0 {
			return 0
		}
		return uint64(t)
	case json.Number:
		n, _ := t.Int64()
		if n < 0 {
			return 0
		}
		return uint64(n)
	case string:
		var n uint64
		_, _ = fmt.Sscanf(t, "%d", &n)
		return n
	}
	return 0
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	var f float64
	_, _ = fmt.Sscanf(s, "%f", &f)
	return f
}

// DeviceTypeLabel returns a human label for a device type.
func DeviceTypeLabel(t string) string {
	switch t {
	case "disk":
		return "Disk"
	case "part":
		return "Partition"
	case "lvm":
		return "LVM volume"
	case "crypt":
		return "Encrypted volume"
	case "raid1", "raid5", "raid10":
		return "RAID volume"
	default:
		return t
	}
}

var _ = os.Getpid
