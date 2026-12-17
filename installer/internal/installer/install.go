package installer

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Confirmer asks the operator to confirm the destructive installation.
type Confirmer interface {
	// Confirm returns nil when the operator typed the exact expected phrase.
	Confirm(prompt, expected string) error
}

// ConfirmFunc adapts a function to Confirmer.
type ConfirmFunc func(prompt, expected string) error

// Confirm implements Confirmer.
func (f ConfirmFunc) Confirm(prompt, expected string) error { return f(prompt, expected) }

// ConfirmationPhrase is the exact text the operator must type.
func ConfirmationPhrase(disk string) string { return "ERASE " + disk }

// Install performs a complete unattended installation.
//
// The caller must supply a runner; DryRunner prints commands instead of
// executing them. Install is intentionally not called anywhere in the running
// DinhoOS system, only by the installer image.
func Install(ctx context.Context, cfg Config, p Probe, r Runner, out io.Writer, confirmer Confirmer) error {
	if out == nil {
		out = io.Discard
	}
	if err := ValidateConfig(cfg, p); err != nil {
		return err
	}
	manifest, err := VerifyPayload(cfg.PayloadDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "DinhoOS %s installation payload verified (%d files).\n", manifest.Version, len(manifest.Files))
	fmt.Fprintf(out, "Target disk: %s\n", cfg.TargetDisk)
	for _, line := range Plan(cfg) {
		fmt.Fprintf(out, "  %s\n", line)
	}
	if !cfg.AssumeYes {
		if confirmer == nil {
			return errors.New("confirmation is required; pass --yes only for unattended installs")
		}
		if err := confirmer.Confirm(
			fmt.Sprintf("Type %q to destroy all data on %s", ConfirmationPhrase(cfg.TargetDisk), cfg.TargetDisk),
			ConfirmationPhrase(cfg.TargetDisk),
		); err != nil {
			return err
		}
	}

	mr := cfg.mountRoot()
	esp := PartitionPath(cfg.TargetDisk, 1)
	root := PartitionPath(cfg.TargetDisk, 2)

	run := func(name string, args ...string) (string, error) {
		return runInput(ctx, r, out, "", name, args...)
	}
	runSecret := func(stdin, name string, args ...string) (string, error) {
		return runInput(ctx, r, out, stdin, name, args...)
	}

	// Partitioning. wipefs/sgdisk are idempotent enough to rerun after a
	// failed attempt, and every destructive tool is addressed by explicit
	// device path with no globbing.
	mkfsRoot := []string{"mkfs.ext4", "-F", "-L", "DINHOOS_ROOT", root}
	switch cfg.filesystem() {
	case "btrfs":
		mkfsRoot = []string{"mkfs.btrfs", "-f", "-L", "DINHOOS_ROOT", root}
	case "xfs":
		mkfsRoot = []string{"mkfs.xfs", "-f", "-L", "DINHOOS_ROOT", root}
	}
	steps := [][]string{
		{"wipefs", "-a", cfg.TargetDisk},
		{"sgdisk", "--zap-all", cfg.TargetDisk},
		{"sgdisk", "--clear", "--new=1:0:+512M", "--typecode=1:ef00",
			"--new=2:0:0", "--typecode=2:8300", cfg.TargetDisk},
		{"partprobe", cfg.TargetDisk},
		{"udevadm", "settle"},
		{"mkfs.fat", "-F32", "-n", "DINHOOS_EFI", esp},
		mkfsRoot,
	}
	for _, step := range steps {
		if _, err := run(step[0], step[1:]...); err != nil {
			return fmt.Errorf("prepare disk: %w", err)
		}
	}

	if err := os.MkdirAll(mr, 0o755); err != nil {
		return fmt.Errorf("create mount root: %w", err)
	}
	if _, err := run("mount", root, mr); err != nil {
		return fmt.Errorf("mount root filesystem: %w", err)
	}
	// Unmount everything, deepest first, even on failure.
	defer func() {
		_, _ = r.Run(context.WithoutCancel(ctx), "umount", []string{"-R", mr}, "")
	}()

	if err := os.MkdirAll(filepath.Join(mr, "boot"), 0o755); err != nil {
		return fmt.Errorf("create boot directory: %w", err)
	}
	if _, err := run("mount", esp, filepath.Join(mr, "boot")); err != nil {
		return fmt.Errorf("mount EFI system partition: %w", err)
	}

	if _, err := run("pacstrap", append([]string{"-K", mr}, cfg.allPackages()...)...); err != nil {
		return fmt.Errorf("install base system: %w", err)
	}

	fstab, err := run("genfstab", "-U", mr)
	if err != nil {
		return fmt.Errorf("generate fstab: %w", err)
	}
	if err := writeFile(filepath.Join(mr, "etc/fstab"), fstab); err != nil {
		return fmt.Errorf("write fstab: %w", err)
	}

	if err := configureBase(cfg, mr, out, run); err != nil {
		return err
	}
	if err := applyNetworkConfig(cfg, mr, out); err != nil {
		return err
	}
	if err := createSwap(cfg, mr, out, run); err != nil {
		return err
	}
	if err := createUser(cfg, mr, out, run, runSecret); err != nil {
		return err
	}
	if err := installPayload(cfg.PayloadDir, mr, out); err != nil {
		return fmt.Errorf("install DinhoOS payload: %w", err)
	}
	if err := applySystemConfigAndUnits(cfg, mr, out, run); err != nil {
		return err
	}
	if err := installBootloader(cfg, mr, out, run, p); err != nil {
		return err
	}

	fmt.Fprintf(out, "\nInstallation complete. Remove the installation media and reboot into DinhoOS.\n")
	fmt.Fprintf(out, "The dashboard is reachable on https://%s.local or the server address once Caddy starts.\n", cfg.Hostname)
	fmt.Fprintf(out, "A one-time setup token is written to /var/lib/dinhoos/setup-token on first boot.\n")
	return nil
}

func configureBase(cfg Config, mr string, out io.Writer, run func(string, ...string) (string, error)) error {
	hostname := cfg.Hostname + "\n"
	files := map[string]string{
		"etc/hostname":      hostname,
		"etc/hosts":         "127.0.0.1\tlocalhost\n::1\t\tlocalhost\n127.0.1.1\t" + cfg.fqdn() + "\t" + cfg.Hostname + "\n",
		"etc/locale.gen":    cfg.Locale + " UTF-8\n",
		"etc/locale.conf":   "LANG=" + cfg.Locale + "\n",
		"etc/vconsole.conf": "KEYMAP=us\n",
	}
	for rel, body := range files {
		full := filepath.Join(mr, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(full), err)
		}
		if err := writeFile(full, body); err != nil {
			return fmt.Errorf("write %s: %w", rel, err)
		}
	}
	if _, err := run("arch-chroot", mr, "ln", "-sf", filepath.Join("/usr/share/zoneinfo", cfg.Timezone), "/etc/localtime"); err != nil {
		return fmt.Errorf("set timezone: %w", err)
	}
	if _, err := run("arch-chroot", mr, "hwclock", "--systohc"); err != nil {
		fmt.Fprintf(out, "warning: could not write hardware clock: %v\n", err)
	}
	for _, args := range [][]string{
		{"locale-gen"},
		{"systemd-machine-id-setup"},
		{"systemd-firstboot", "--locale=" + cfg.Locale, "--keymap=us", "--timezone=" + cfg.Timezone, "--hostname=" + cfg.Hostname},
	} {
		if _, err := run("arch-chroot", append([]string{mr}, args...)...); err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
	}
	return nil
}

func createSwap(cfg Config, mr string, out io.Writer, run func(string, ...string) (string, error)) error {
	if cfg.SwapGiB <= 0 {
		return nil
	}
	size := strconv.Itoa(cfg.SwapGiB*1024) + "M"
	fmt.Fprintf(out, ":: creating %s swapfile\n", size)
	swapPath := filepath.Join(mr, "swapfile")
	for _, args := range [][]string{
		{"fallocate", "-l", size, swapPath},
		{"chmod", "600", swapPath},
		{"mkswap", swapPath},
	} {
		if _, err := run(args[0], args[1:]...); err != nil {
			return fmt.Errorf("create swapfile: %w", err)
		}
	}
	fstab := "/swapfile none swap defaults 0 0\n"
	file, err := os.OpenFile(filepath.Join(mr, "etc/fstab"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("append swap to fstab: %w", err)
	}
	defer file.Close()
	if _, err := file.WriteString(fstab); err != nil {
		return fmt.Errorf("append swap to fstab: %w", err)
	}
	return nil
}

func createUser(
	cfg Config,
	mr string,
	out io.Writer,
	run func(string, ...string) (string, error),
	runSecret func(string, string, ...string) (string, error),
) error {
	// The password is never placed on a command line; it is streamed to
	// chpasswd over stdin inside the chroot.
	if _, err := run("arch-chroot", mr, "useradd", "-m", "-G", "wheel,docker",
		"-c", cfg.FullName, "-s", "/bin/bash", cfg.Username); err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	fmt.Fprintf(out, ":: setting password for %s (hidden)\n", cfg.Username)
	shadow := cfg.Username + ":" + cfg.Password + "\n"
	if _, err := runSecret(shadow, "arch-chroot", mr, "chpasswd"); err != nil {
		return fmt.Errorf("set user password: %w", err)
	}
	if _, err := run("arch-chroot", mr, "passwd", "-l", "root"); err != nil {
		return fmt.Errorf("lock root account: %w", err)
	}
	if cfg.SSHKeyFile != "" {
		body, err := os.ReadFile(cfg.SSHKeyFile)
		if err != nil {
			return fmt.Errorf("read SSH public key: %w", err)
		}
		key := strings.TrimSpace(string(body))
		if !strings.HasPrefix(key, "ssh-") {
			return errors.New("SSH key file does not contain a public key")
		}
		sshDir := filepath.Join(mr, "home", cfg.Username, ".ssh")
		if err := os.MkdirAll(sshDir, 0o700); err != nil {
			return fmt.Errorf("create .ssh directory: %w", err)
		}
		if err := os.WriteFile(filepath.Join(sshDir, "authorized_keys"), []byte(key+"\n"), 0o600); err != nil {
			return fmt.Errorf("write authorized_keys: %w", err)
		}
		if _, err := run("arch-chroot", mr, "chown", "-R",
			cfg.Username+":"+cfg.Username, "/home/"+cfg.Username+"/.ssh"); err != nil {
			return fmt.Errorf("chown .ssh: %w", err)
		}
		fmt.Fprintf(out, ":: installed administrator SSH key\n")
	}
	return nil
}

// applyNetworkConfig writes a NetworkManager keyfile for a static address.
// DHCP needs no file: NetworkManager autoconnects wired interfaces by
// default on the installed system.
func applyNetworkConfig(cfg Config, mr string, out io.Writer) error {
	if cfg.NetworkMode != "static" {
		fmt.Fprintf(out, ":: network mode dhcp for %s\n", cfg.NetworkInterface)
		return nil
	}
	id, err := newUUID()
	if err != nil {
		return fmt.Errorf("create connection uuid: %w", err)
	}
	var b strings.Builder
	b.WriteString("[connection]\n")
	b.WriteString("id=dinhoos-static\n")
	b.WriteString("uuid=" + id + "\n")
	b.WriteString("type=ethernet\n")
	b.WriteString("interface-name=" + cfg.NetworkInterface + "\n")
	b.WriteString("autoconnect=true\n\n")
	b.WriteString("[ipv4]\nmethod=manual\n")
	b.WriteString("address1=" + cfg.StaticAddress + "," + cfg.StaticGateway + "\n")
	if len(cfg.StaticDNS) > 0 {
		b.WriteString("dns=" + strings.Join(cfg.StaticDNS, ";") + ";\n")
	}
	b.WriteString("\n[ipv6]\nmethod=disabled\n")
	dir := filepath.Join(mr, "etc/NetworkManager/system-connections")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create NetworkManager connection directory: %w", err)
	}
	path := filepath.Join(dir, "dinhoos-static.nmconnection")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write NetworkManager connection: %w", err)
	}
	fmt.Fprintf(out, ":: wrote static network connection for %s (%s)\n", cfg.NetworkInterface, cfg.StaticAddress)
	return nil
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40 // version 4
	raw[8] = (raw[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

// runInput executes one command, optionally streaming stdin. Secret input is
// never echoed to the log.
func runInput(ctx context.Context, r Runner, out io.Writer, stdin, name string, args ...string) (string, error) {
	fmt.Fprintf(out, ":: %s %s\n", name, strings.Join(args, " "))
	result, err := r.Run(ctx, name, args, stdin)
	if err != nil {
		return result, fmt.Errorf("%s: %w", name, err)
	}
	return result, nil
}

func applySystemConfigAndUnits(cfg Config, mr string, out io.Writer, run func(string, ...string) (string, error)) error {
	if _, err := run("arch-chroot", mr, "systemd-sysusers"); err != nil {
		return fmt.Errorf("systemd-sysusers: %w", err)
	}
	if _, err := run("arch-chroot", mr, "systemd-tmpfiles", "--create"); err != nil {
		return fmt.Errorf("systemd-tmpfiles: %w", err)
	}
	if units := cfg.enabledUnits(); len(units) > 0 {
		args := append([]string{mr, "systemctl", "enable"}, units...)
		if _, err := run("arch-chroot", args...); err != nil {
			return fmt.Errorf("enable units: %w", err)
		}
	} else {
		fmt.Fprintf(out, "warning: no units selected to enable\n")
	}
	if _, err := run("arch-chroot", mr, "systemctl", "enable", "fstrim.timer"); err != nil {
		fmt.Fprintf(out, "warning: could not enable fstrim.timer: %v\n", err)
	}
	return nil
}

// payloadTargets maps payload prefixes to their final location. The mapping is
// intentionally explicit so a stray file in the payload cannot overwrite an
// arbitrary path on the target system.
var payloadTargets = []struct {
	prefix string
	target string
	mode   os.FileMode
}{
	{"bin/", "/usr/local/bin", 0o755},
	{"web/", "/usr/share/dinhoos/web", 0o644},
	{"app-store/", "/usr/share/dinhoos/app-store", 0o644},
	{"services/systemd/", "/etc/systemd/system", 0o644},
	{"services/caddy/", "/etc/caddy", 0o644},
	{"services/nftables/", "/etc/nftables.d", 0o644},
	{"services/docker/", "/etc/docker", 0o644},
	{"services/ssh/", "/etc/ssh/sshd_config.d", 0o600},
	{"services/sysusers/", "/etc/sysusers.d", 0o644},
	{"services/tmpfiles/", "/etc/tmpfiles.d", 0o644},
	{"services/sudoers/", "/etc/sudoers.d", 0o440},
	{"config/", "/etc/dinhoos", 0o600},
	{"docs/", "/usr/share/doc/dinhoos", 0o644},
}

func installPayload(dir, mr string, out io.Writer) error {
	count := 0
	for _, entry := range payloadTargets {
		source := filepath.Join(dir, filepath.FromSlash(strings.TrimSuffix(entry.prefix, "/")))
		info, err := os.Stat(source)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("payload path %s is not a directory", source)
		}
		err = filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			if strings.Contains(rel, "..") || filepath.IsAbs(rel) {
				return fmt.Errorf("unsafe payload path %s", path)
			}
			target := filepath.Join(mr, entry.target, rel)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := entry.mode
			if strings.HasSuffix(target, ".service") || strings.HasSuffix(target, ".timer") || strings.HasSuffix(target, ".conf") {
				if entry.mode == 0o644 {
					mode = 0o644
				}
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, body, mode); err != nil {
				return err
			}
			count++
			return nil
		})
		if err != nil {
			return err
		}
	}
	if count == 0 {
		return errors.New("payload contained no installable files")
	}
	fmt.Fprintf(out, ":: installed %d payload files\n", count)
	return nil
}

func installBootloader(cfg Config, mr string, out io.Writer, run func(string, ...string) (string, error), p Probe) error {
	root := PartitionPath(cfg.TargetDisk, 2)
	uuid, err := run("blkid", "-s", "UUID", "-o", "value", root)
	uuid = strings.TrimSpace(uuid)
	if err != nil || uuid == "" {
		return fmt.Errorf("read root filesystem UUID: %w", err)
	}
	esp := PartitionPath(cfg.TargetDisk, 1)
	if _, err := run("blkid", "-s", "UUID", "-o", "value", esp); err != nil {
		return fmt.Errorf("read EFI partition UUID: %w", err)
	}

	if _, err := run("arch-chroot", mr, "bootctl", "--esp-path=/boot", "install"); err != nil {
		return fmt.Errorf("install systemd-boot: %w", err)
	}
	loader := "default dinhoos.conf\ntimeout 3\neditor no\nconsole-mode max\n"
	if err := writeFile(filepath.Join(mr, "boot/loader/loader.conf"), loader); err != nil {
		return fmt.Errorf("write bootloader configuration: %w", err)
	}
	ucode := "intel-ucode.img"
	if vendor, err := p.ReadFile("/proc/cpuinfo"); err == nil && strings.Contains(string(vendor), "AuthenticAMD") {
		ucode = "amd-ucode.img"
	}
	entry := fmt.Sprintf(`title   DinhoOS
linux   /vmlinuz-linux
initrd  /%s
initrd  /initramfs-linux.img
options root=UUID=%s rw quiet loglevel=3
`, ucode, uuid)
	if err := writeFile(filepath.Join(mr, "boot/loader/entries/dinhoos.conf"), entry); err != nil {
		return fmt.Errorf("write boot entry: %w", err)
	}
	if _, err := run("arch-chroot", mr, "mkinitcpio", "-P"); err != nil {
		return fmt.Errorf("build initramfs: %w", err)
	}
	if _, err := run("arch-chroot", mr, "systemctl", "enable", "systemd-boot-update.service"); err != nil {
		fmt.Fprintf(out, "warning: could not enable systemd-boot-update.service: %v\n", err)
	}
	return nil
}

func writeFile(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o644)
}
