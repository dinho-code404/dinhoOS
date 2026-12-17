// DinhoOS interactive and unattended disk installer.
//
// This binary is intended to run only inside the DinhoOS live installation ISO.
// It validates UEFI firmware, disk size, unmounted state, and payload
// checksums before asking for explicit confirmation to erase the target disk.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/dinhoos/dinhoos/installer/internal/installer"
	"github.com/dinhoos/dinhoos/installer/internal/webinstall"
	"golang.org/x/term"
)

func main() {
	cfg := installer.Defaults()
	var (
		planOnly      bool
		verifyOnly    bool
		dryRun        bool
		webMode       bool
		webAddr       string
		webRoot       string
		disableUnits  repeatFlag
		extraPackages repeatFlag
		staticDNS     repeatFlag
	)

	flag.StringVar(&cfg.TargetDisk, "disk", "", "whole target block device (for example /dev/sda or /dev/nvme0n1)")
	flag.StringVar(&cfg.Hostname, "hostname", cfg.Hostname, "system hostname")
	flag.StringVar(&cfg.Timezone, "timezone", cfg.Timezone, "timezone from /usr/share/zoneinfo")
	flag.StringVar(&cfg.Locale, "locale", cfg.Locale, "UTF-8 locale")
	flag.StringVar(&cfg.Username, "username", cfg.Username, "initial local Linux administrator account")
	flag.StringVar(&cfg.FullName, "fullname", cfg.FullName, "full name for the local account")
	flag.IntVar(&cfg.SwapGiB, "swap-gib", cfg.SwapGiB, "swapfile size in GiB (0 disables swap)")
	flag.StringVar(&cfg.PayloadDir, "payload", cfg.PayloadDir, "path to verified installation payload directory")
	flag.StringVar(&cfg.MountRoot, "mount-root", "", "override target mount directory (defaults to /mnt/dinhoos-install)")
	flag.StringVar(&cfg.SSHKeyFile, "ssh-key", "", "SSH public key file for the administrator account")
	flag.BoolVar(&cfg.AssumeYes, "yes", false, "skip interactive confirmation prompt (unattended installs)")
	flag.StringVar(&cfg.Domain, "domain", "", "optional DNS domain appended to the hostname (for example home.lan)")
	flag.StringVar(&cfg.Filesystem, "filesystem", "", "root filesystem: ext4 (default), btrfs or xfs")
	flag.StringVar(&cfg.NetworkMode, "network-mode", "", "networking for the installed system: dhcp (default) or static")
	flag.StringVar(&cfg.NetworkInterface, "network-interface", "", "interface name for a static connection (for example ens3)")
	flag.StringVar(&cfg.StaticAddress, "static-address", "", "static IPv4 address in CIDR notation (for example 192.168.1.50/24)")
	flag.StringVar(&cfg.StaticGateway, "static-gateway", "", "default gateway for a static connection")
	flag.Var(&staticDNS, "static-dns", "DNS server for a static connection (repeatable)")
	flag.Var(&disableUnits, "disable-unit", "systemd unit to leave disabled (repeatable)")
	flag.Var(&extraPackages, "extra-package", "extra Arch package to install (repeatable)")
	flag.BoolVar(&webMode, "web", false, "serve the web installer wizard and API instead of the CLI")
	flag.StringVar(&webAddr, "web-addr", "127.0.0.1:8081", "address for --web mode (loopback by default)")
	flag.StringVar(&webRoot, "web-root", "/usr/share/dinhoos/install/payload/web", "built web UI directory served by --web mode")
	flag.BoolVar(&planOnly, "plan", false, "validate configuration and print the installation plan without modifying disks")
	flag.BoolVar(&verifyOnly, "verify-payload", false, "verify payload checksums and exit")
	flag.BoolVar(&dryRun, "dry-run", false, "run preflight checks and print commands without executing them")
	flag.Parse()

	if verifyOnly {
		manifest, err := installer.VerifyPayload(cfg.PayloadDir)
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Payload %s verified (%d files).\n", manifest.Version, len(manifest.Files))
		return
	}

	cfg.DisabledUnits = append(cfg.DisabledUnits, disableUnits...)
	cfg.ExtraPackages = append(cfg.ExtraPackages, extraPackages...)
	cfg.StaticDNS = append(cfg.StaticDNS, staticDNS...)

	if webMode {
		srv, err := webinstall.New(webinstall.Options{
			Addr:     webAddr,
			WebRoot:  webRoot,
			Payload:  cfg.PayloadDir,
			DryRun:   dryRun,
			Defaults: cfg,
		})
		if err != nil {
			fatal(err)
		}
		fmt.Printf("DinhoOS web installer on http://%s/install (root directory: %s)\n", webAddr, webRoot)
		if err := srv.Serve(); err != nil {
			fatal(err)
		}
		return
	}

	probe := installer.RealProbe{}
	reader := bufio.NewReader(os.Stdin)

	if cfg.TargetDisk == "" {
		cfg.TargetDisk = promptLine(reader, "Target whole disk (e.g. /dev/sda)", "")
	}
	if !planOnly && cfg.Password == "" {
		var err error
		cfg.Password, err = promptPassword(reader)
		if err != nil {
			fatal(err)
		}
	}

	if planOnly {
		// Allow plan inspection without entering a real password when --plan is passed.
		if cfg.Password == "" {
			cfg.Password = "Plan-Check-Placeholder-9!"
		}
		if err := installer.ValidateConfig(cfg, probe); err != nil {
			fatal(err)
		}
		for _, line := range installer.Plan(cfg) {
			fmt.Println(line)
		}
		return
	}

	if !dryRun && os.Geteuid() != 0 {
		fatal(errors.New("dinhoos-installer must be run as root inside the live ISO (or pass --dry-run)"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var runner installer.Runner = installer.ExecRunner{Log: os.Stdout}
	if dryRun {
		runner = installer.DryRunner{Log: os.Stdout}
	}

	confirmer := installer.ConfirmFunc(func(prompt, expected string) error {
		fmt.Printf("\n%s: ", prompt)
		line, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("read confirmation: %w", err)
		}
		if strings.TrimSpace(line) != expected {
			return errors.New("confirmation phrase did not match; aborted without modifying any disk")
		}
		return nil
	})

	if err := installer.Install(ctx, cfg, probe, runner, os.Stdout, confirmer); err != nil {
		fatal(err)
	}
}

func promptLine(reader *bufio.Reader, label, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return def
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptPassword(reader *bufio.Reader) (string, error) {
	if env := os.Getenv("DINHOOS_INSTALL_PASSWORD"); env != "" {
		return env, nil
	}
	readSecret := func(prompt string) (string, error) {
		fmt.Print(prompt)
		fd := int(os.Stdin.Fd())
		if term.IsTerminal(fd) {
			raw, err := term.ReadPassword(fd)
			fmt.Println()
			if err != nil {
				return "", err
			}
			return string(raw), nil
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	p1, err := readSecret("Local account password: ")
	if err != nil {
		return "", err
	}
	p2, err := readSecret("Confirm password: ")
	if err != nil {
		return "", err
	}
	if p1 != p2 {
		return "", errors.New("passwords do not match")
	}
	return p1, nil
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "dinhoos-installer: %v\n", err)
	os.Exit(1)
}

// repeatFlag collects a repeatable string flag such as --extra-package.
type repeatFlag []string

func (f *repeatFlag) String() string { return strings.Join(*f, ",") }

func (f *repeatFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*f = append(*f, part)
		}
	}
	return nil
}
