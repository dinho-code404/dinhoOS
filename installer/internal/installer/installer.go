// Package installer implements the DinhoOS disk installer.
//
// It is deliberately a small, auditable program: every destructive action is
// gated on preflight validation, an explicit confirmation phrase, and a
// verified installation payload. Nothing in this package is imported by the
// running DinhoOS system.
package installer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	// MinDiskBytes refuses targets smaller than this. Arch plus Docker images
	// grows quickly, so 16 GiB is the practical floor.
	MinDiskBytes = 16 << 30

	// MountRoot is where the new system is assembled.
	MountRoot = "/mnt/dinhoos-install"

	defaultPayload = "/usr/share/dinhoos/install/payload"
)

// BlockDevice is the subset of block-device information the installer needs.
type BlockDevice struct {
	Path       string
	Size       uint64
	Rotational bool
	Model      string
}

// Probe abstracts the host so validation is testable without root.
type Probe interface {
	IsEFI() bool
	BlockDevice(path string) (BlockDevice, error)
	MountedSources() ([]string, error)
	Exists(path string) bool
	ReadFile(path string) ([]byte, error)
}

// Runner executes an external command and returns its standard output.
type Runner interface {
	Run(ctx context.Context, name string, args []string, stdin string) (string, error)
}

// Config contains every input required for an unattended installation.
//
// The zero value of the newer fields selects the historical defaults
// (ext4 root filesystem, DHCP networking, all EnabledUnits enabled), so the
// CLI flags and existing tests keep their original behaviour.
type Config struct {
	TargetDisk string
	Hostname   string
	// Domain is an optional DNS domain appended to Hostname (for example
	// "home.lan"); empty means no domain suffix.
	Domain     string
	Timezone   string
	Locale     string
	Username   string
	FullName   string
	Password   string
	SwapGiB    int
	PayloadDir string
	MountRoot  string
	SSHKeyFile string
	AssumeYes  bool
	// Filesystem is the root filesystem: "", "ext4", "btrfs" or "xfs".
	Filesystem string
	// NetworkMode is "", "dhcp" or "static".
	NetworkMode      string
	NetworkInterface string
	StaticAddress    string // CIDR notation, for example "192.168.1.50/24"
	StaticGateway    string
	StaticDNS        []string
	// DisabledUnits lists EnabledUnits that must not be enabled.
	DisabledUnits []string
	// EnableExtraUnits lists additional units to enable (for example
	// "libvirtd" when virtualization packages were requested).
	EnableExtraUnits []string
	// ExtraPackages are additional Arch packages installed with pacstrap.
	ExtraPackages []string
}

func (c Config) mountRoot() string {
	if c.MountRoot != "" {
		return c.MountRoot
	}
	return MountRoot
}

// Defaults returns conservative installer defaults.
func Defaults() Config {
	return Config{
		Hostname:   "dinhoos",
		Timezone:   "UTC",
		Locale:     "en_US.UTF-8",
		Username:   "admin",
		FullName:   "DinhoOS Administrator",
		SwapGiB:    2,
		PayloadDir: defaultPayload,
	}
}

var (
	diskRe      = regexp.MustCompile(`^/dev/(sd[a-z]+|nvme[0-9]+n[0-9]+|vd[a-z]+|xvd[a-z]+|mmcblk[0-9]+|loop[0-9]+)$`)
	hostnameRe  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	ifaceRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,15}$`)
	extraUnitRe = regexp.MustCompile(`^[A-Za-z0-9@_.-]+$`)
	packageRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]*$`)
	usernameRe  = regexp.MustCompile(`^[a-z_][a-z0-9_-]{1,31}$`)
	localeRe    = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}\.UTF-8$`)
)

// ValidateConfig performs every check that can be done without touching a
// disk. It is safe to call before showing the confirmation prompt.
func ValidateConfig(cfg Config, p Probe) error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if !diskRe.MatchString(cfg.TargetDisk) {
		add("target disk %q must be a whole block device such as /dev/sda or /dev/nvme0n1", cfg.TargetDisk)
	} else {
		dev, err := p.BlockDevice(cfg.TargetDisk)
		if err != nil {
			add("target disk is not usable: %v", err)
		} else if dev.Size < MinDiskBytes {
			add("target disk %s is %s; at least %s is required", cfg.TargetDisk,
				humanBytes(dev.Size), humanBytes(MinDiskBytes))
		}
	}
	if !hostnameRe.MatchString(cfg.Hostname) {
		add("hostname %q must be a valid DNS label (1-63 letters, digits or hyphens)", cfg.Hostname)
	}
	if cfg.Domain != "" {
		for _, label := range strings.Split(cfg.Domain, ".") {
			if !hostnameRe.MatchString(label) {
				add("domain %q must be dot-separated DNS labels", cfg.Domain)
				break
			}
		}
	}
	switch cfg.Filesystem {
	case "", "ext4", "btrfs", "xfs":
	default:
		add("filesystem %q must be one of ext4, btrfs, xfs", cfg.Filesystem)
	}
	switch cfg.NetworkMode {
	case "", "dhcp":
	case "static":
		if cfg.NetworkInterface == "" || !ifaceRe.MatchString(cfg.NetworkInterface) {
			add("static networking requires a valid interface name")
		}
		if _, err := netip.ParsePrefix(cfg.StaticAddress); err != nil {
			add("static address %q must be CIDR notation such as 192.168.1.50/24", cfg.StaticAddress)
		}
		if _, err := netip.ParseAddr(cfg.StaticGateway); err != nil {
			add("static gateway %q must be an IP address", cfg.StaticGateway)
		}
		for _, dns := range cfg.StaticDNS {
			if _, err := netip.ParseAddr(dns); err != nil {
				add("DNS server %q must be an IP address", dns)
			}
		}
	default:
		add("network mode %q must be dhcp or static", cfg.NetworkMode)
	}
	for _, unit := range cfg.DisabledUnits {
		if !contains(EnabledUnits, unit) && !contains(cfg.EnableExtraUnits, unit) {
			add("unit %q cannot be disabled because it is never enabled", unit)
		}
	}
	for _, unit := range cfg.EnableExtraUnits {
		if !extraUnitRe.MatchString(unit) {
			add("extra unit name %q is invalid", unit)
		}
	}
	for _, pkg := range cfg.ExtraPackages {
		if !packageRe.MatchString(pkg) {
			add("extra package name %q is invalid", pkg)
		}
	}
	if !localeRe.MatchString(cfg.Locale) {
		add("locale %q must look like en_US.UTF-8", cfg.Locale)
	}
	if !usernameRe.MatchString(cfg.Username) || cfg.Username == "root" {
		add("username %q is invalid or reserved", cfg.Username)
	}
	if err := CheckPassword(cfg.Password, cfg.Username); err != nil {
		add("%v", err)
	}
	if cfg.SwapGiB < 0 || cfg.SwapGiB > 64 {
		add("swap size must be between 0 and 64 GiB")
	}
	if cfg.Timezone == "" || strings.Contains(cfg.Timezone, "..") ||
		!p.Exists(filepath.Join("/usr/share/zoneinfo", cfg.Timezone)) {
		add("timezone %q is not installed; choose a name from /usr/share/zoneinfo", cfg.Timezone)
	}

	if !p.IsEFI() {
		add("UEFI firmware was not detected; DinhoOS only supports UEFI boot")
	}

	if cfg.TargetDisk != "" {
		mounted, err := p.MountedSources()
		if err != nil {
			add("cannot read the mount table: %v", err)
		}
		for _, source := range mounted {
			if source == cfg.TargetDisk || isPartitionOf(source, cfg.TargetDisk) {
				add("refusing to install to %s: %s is currently mounted", cfg.TargetDisk, source)
				break
			}
		}
	}

	if cfg.PayloadDir == "" {
		add("installation payload directory is required")
	} else if !p.Exists(filepath.Join(cfg.PayloadDir, "manifest.json")) {
		add("installation payload at %s is missing manifest.json", cfg.PayloadDir)
	}

	if len(problems) > 0 {
		return fmt.Errorf("refusing to install:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// CheckPassword enforces the same baseline as the dashboard account policy.
func CheckPassword(password, username string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	if len(password) > 256 {
		return errors.New("password must be at most 256 characters")
	}
	classes := 0
	var lower, upper, digit, symbol bool
	for _, r := range password {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			symbol = true
		}
	}
	for _, present := range []bool{lower, upper, digit, symbol} {
		if present {
			classes++
		}
	}
	if classes < 3 {
		return errors.New("password must use at least three of: lowercase, uppercase, digits, symbols")
	}
	for _, weak := range []string{"password", "dinhoos", "administrator", "letmein", "qwerty"} {
		if strings.Contains(strings.ToLower(password), weak) {
			return fmt.Errorf("password must not contain the weak phrase %q", weak)
		}
	}
	if username != "" && strings.Contains(strings.ToLower(password), strings.ToLower(username)) {
		return errors.New("password must not contain the username")
	}
	return nil
}

// Plan renders the destructive command sequence for review. It never executes
// anything and intentionally omits passwords.
func Plan(cfg Config) []string {
	esp := PartitionPath(cfg.TargetDisk, 1)
	root := PartitionPath(cfg.TargetDisk, 2)
	mr := cfg.mountRoot()
	mkfs := "mkfs.ext4 -F -L DINHOOS_ROOT " + root
	switch cfg.filesystem() {
	case "btrfs":
		mkfs = "mkfs.btrfs -f -L DINHOOS_ROOT " + root
	case "xfs":
		mkfs = "mkfs.xfs -f -L DINHOOS_ROOT " + root
	}
	steps := []string{
		"wipefs -a " + cfg.TargetDisk,
		"sgdisk --zap-all " + cfg.TargetDisk,
		"sgdisk --clear --new=1:0:+512M --typecode=1:ef00 --new=2:0:0 --typecode=2:8300 " + cfg.TargetDisk,
		"partprobe " + cfg.TargetDisk,
		"udevadm settle",
		"mkfs.fat -F32 -n DINHOOS_EFI " + esp,
		mkfs,
		"mount " + root + " " + mr,
		"mount " + esp + " " + mr + "/boot",
		"pacstrap -K " + mr + " " + strings.Join(cfg.allPackages(), " "),
		"genfstab -U " + mr + " > " + mr + "/etc/fstab",
		"arch-chroot " + mr + " mkinitcpio -P",
		"arch-chroot " + mr + " bootctl --esp-path=/boot install",
		"arch-chroot " + mr + " useradd -m -G wheel,docker -c '<full name>' -s /bin/bash " + cfg.Username,
		"arch-chroot " + mr + " chpasswd            # password supplied on stdin",
		"arch-chroot " + mr + " passwd -l root",
		"arch-chroot " + mr + " systemd-sysusers",
		"arch-chroot " + mr + " systemd-tmpfiles --create",
		"arch-chroot " + mr + " systemctl enable " + strings.Join(cfg.enabledUnits(), " "),
	}
	if cfg.NetworkMode == "static" {
		steps = append(steps, fmt.Sprintf(
			"write NetworkManager connection for %s (static %s via %s)", cfg.NetworkInterface, cfg.StaticAddress, cfg.StaticGateway))
	}
	steps = append(steps,
		"copy verified payload into "+mr,
		"umount "+mr+"/boot",
		"umount "+mr,
	)
	return steps
}

// Packages is the Arch package set installed into the new system.
var Packages = []string{
	"base", "linux", "linux-firmware", "intel-ucode", "amd-ucode",
	"systemd", "systemd-sysvcompat", "sudo", "networkmanager",
	"openssh", "docker", "docker-compose", "caddy", "nftables",
	"smartmontools", "util-linux", "e2fsprogs", "dosfstools",
	"btrfs-progs", "xfsprogs", "exfatprogs", "archlinux-keyring",
	"ca-certificates", "curl", "jq", "logrotate", "pacman-contrib",
	"tzdata", "less", "nano",
}

// EnabledUnits are enabled in the installed system.
var EnabledUnits = []string{
	"NetworkManager", "sshd", "docker", "caddy", "nftables",
	"systemd-timesyncd", "dinhoos-helper", "dinhoos-core",
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// filesystem returns the effective root filesystem, defaulting to ext4.
func (c Config) filesystem() string {
	if c.Filesystem == "" {
		return "ext4"
	}
	return c.Filesystem
}

// fqdn returns hostname plus the configured domain, or hostname.localdomain
// when no domain was given.
func (c Config) fqdn() string {
	if c.Domain != "" {
		return c.Hostname + "." + c.Domain
	}
	return c.Hostname + ".localdomain"
}

// enabledUnits returns EnabledUnits minus DisabledUnits, plus any
// EnableExtraUnits that are not disabled.
func (c Config) enabledUnits() []string {
	var out []string
	for _, unit := range EnabledUnits {
		if !contains(c.DisabledUnits, unit) {
			out = append(out, unit)
		}
	}
	for _, unit := range c.EnableExtraUnits {
		if !contains(c.DisabledUnits, unit) && !contains(out, unit) {
			out = append(out, unit)
		}
	}
	return out
}

// allPackages returns Packages plus de-duplicated ExtraPackages.
func (c Config) allPackages() []string {
	out := append([]string(nil), Packages...)
	for _, pkg := range c.ExtraPackages {
		if !contains(out, pkg) {
			out = append(out, pkg)
		}
	}
	return out
}

// PartitionPath derives the kernel name of a partition.
func PartitionPath(disk string, index int) string {
	base := filepath.Base(disk)
	if strings.HasPrefix(base, "nvme") || strings.HasPrefix(base, "mmcblk") || strings.HasPrefix(base, "loop") {
		return fmt.Sprintf("%sp%d", disk, index)
	}
	return fmt.Sprintf("%s%d", disk, index)
}

// isPartitionOf reports whether source is a partition of disk without being
// fooled by /dev/sda vs /dev/sdab or by bind mounts.
func isPartitionOf(source, disk string) bool {
	if !strings.HasPrefix(source, disk) || source == disk {
		return false
	}
	rest := strings.TrimPrefix(source, disk)
	if strings.HasPrefix(rest, "p") {
		rest = strings.TrimPrefix(rest, "p")
	}
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func humanBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

// RealProbe reads live system state.
type RealProbe struct{}

func (RealProbe) IsEFI() bool {
	_, err := os.Stat("/sys/firmware/efi")
	return err == nil
}

func (RealProbe) BlockDevice(path string) (BlockDevice, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return BlockDevice{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return BlockDevice{}, err
		}
		path = resolved
		info, err = os.Lstat(path)
		if err != nil {
			return BlockDevice{}, err
		}
	}
	if info.Mode()&os.ModeDevice == 0 || info.Mode()&os.ModeCharDevice != 0 {
		return BlockDevice{}, fmt.Errorf("%s is not a block device", path)
	}
	base := filepath.Base(path)
	if _, err := os.Stat(filepath.Join("/sys/class/block", base, "partition")); err == nil {
		return BlockDevice{}, fmt.Errorf("%s is a partition, not a whole disk", path)
	}
	raw, err := os.ReadFile(filepath.Join("/sys/class/block", base, "size"))
	if err != nil {
		return BlockDevice{}, fmt.Errorf("read device size: %w", err)
	}
	sectors, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return BlockDevice{}, fmt.Errorf("parse device size: %w", err)
	}
	dev := BlockDevice{Path: path, Size: sectors * 512}
	if data, err := os.ReadFile(filepath.Join("/sys/class/block", base, "queue/rotational")); err == nil {
		dev.Rotational = strings.TrimSpace(string(data)) == "1"
	}
	if data, err := os.ReadFile(filepath.Join("/sys/class/block", base, "device/model")); err == nil {
		dev.Model = strings.TrimSpace(string(data))
	}
	return dev, nil
}

func (RealProbe) MountedSources() ([]string, error) {
	file, err := os.Open("/proc/mounts")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var sources []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		source := strings.ReplaceAll(fields[0], `\040`, " ")
		sources = append(sources, source)
	}
	return sources, scanner.Err()
}

func (RealProbe) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (RealProbe) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// ExecRunner runs commands with bounded output.
type ExecRunner struct {
	Log io.Writer
}

var maxOutput = 64 << 20

func (r ExecRunner) Run(ctx context.Context, name string, args []string, stdin string) (string, error) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, "  $ %s %s\n", name, strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr limitedBuffer
	stdout.limit = maxOutput
	stderr.limit = maxOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

type limitedBuffer struct {
	buf   strings.Builder
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		b.buf.Write(p[:remaining])
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }

// DryRunner prints commands without executing them.
type DryRunner struct {
	Log io.Writer
}

func (r DryRunner) Run(_ context.Context, name string, args []string, stdin string) (string, error) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, "  $ %s %s\n", name, strings.Join(args, " "))
		if stdin != "" {
			fmt.Fprintln(r.Log, "    [stdin hidden]")
		}
	}
	return "dry-run", nil
}

// PayloadManifest lists the expected sha256 digest of every payload file.
type PayloadManifest struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

// requiredPayload is the minimum payload the installer accepts.
var requiredPayload = []string{
	"bin/dinhoos-core",
	"bin/dinhoos-helper",
	"web/index.html",
	"app-store/nextcloud.yaml",
	"services/systemd/dinhoos-core.service",
	"services/systemd/dinhoos-helper.service",
	"services/caddy/Caddyfile",
	"services/nftables/dinhoos.nft",
	"services/docker/daemon.json",
	"services/ssh/10-dinhoos.conf",
	"services/sysusers/dinhoos.conf",
	"services/tmpfiles/dinhoos.conf",
}

// VerifyPayload hashes every file and compares it with manifest.json. It runs
// before any destructive command.
func VerifyPayload(dir string) (PayloadManifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return PayloadManifest{}, fmt.Errorf("read payload manifest: %w", err)
	}
	var manifest PayloadManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return PayloadManifest{}, fmt.Errorf("parse payload manifest: %w", err)
	}
	if len(manifest.Files) == 0 {
		return PayloadManifest{}, errors.New("payload manifest lists no files")
	}
	for _, required := range requiredPayload {
		if _, ok := manifest.Files[required]; !ok {
			return PayloadManifest{}, fmt.Errorf("payload manifest is missing %s", required)
		}
	}
	for rel, want := range manifest.Files {
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return PayloadManifest{}, fmt.Errorf("payload manifest contains an unsafe path %q", rel)
		}
		body, err := os.ReadFile(filepath.Join(dir, clean))
		if err != nil {
			return PayloadManifest{}, fmt.Errorf("read payload file %s: %w", rel, err)
		}
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != strings.ToLower(want) {
			return PayloadManifest{}, fmt.Errorf("payload file %s failed checksum verification", rel)
		}
	}
	return manifest, nil
}
