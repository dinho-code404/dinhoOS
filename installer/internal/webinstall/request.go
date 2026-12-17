package webinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dinhoos/dinhoos/installer/internal/installer"
)

// Request is one wizard submission. Field names are the API contract with
// frontend/src/pages/Installer.tsx.
type Request struct {
	Mode       string `json:"mode"`
	Locale     string `json:"locale"`
	Timezone   string `json:"timezone"`
	Disk       string `json:"disk"`
	Filesystem string `json:"filesystem"`
	Storage    string `json:"storage"`
	Network    struct {
		Mode      string   `json:"mode"`
		Interface string   `json:"interface"`
		Address   string   `json:"address"`
		Gateway   string   `json:"gateway"`
		DNS       []string `json:"dns"`
	} `json:"network"`
	Hostname string `json:"hostname"`
	Domain   string `json:"domain"`
	Admin    struct {
		Username string `json:"username"`
		FullName string `json:"fullName"`
		Password string `json:"password"`
		SSHKey   string `json:"sshKey"`
	} `json:"admin"`
	Security struct {
		SSH      *bool `json:"ssh"`
		Firewall *bool `json:"firewall"`
	} `json:"security"`
	// Services maps catalog ids (dashboard, docker, ssh, firewall,
	// network, timesync) to enabled/disabled. A missing id means enabled.
	Services       map[string]bool `json:"services"`
	Virtualization bool            `json:"virtualization"`
	// Packages lists utility catalog ids (htop, vim, ...), not raw
	// package names, so the wizard can only pick audited packages.
	Packages []string `json:"packages"`
	// Confirmation must equal installer.ConfirmationPhrase(disk).
	Confirmation string `json:"confirmation"`
}

type serviceDef struct {
	ID    string
	Label string
	Units []string
}

var serviceCatalog = []serviceDef{
	{"dashboard", "Dashboard (dinhoos-core, helper, Caddy)", []string{"dinhoos-core", "dinhoos-helper", "caddy"}},
	{"docker", "Docker and Compose", []string{"docker"}},
	{"ssh", "SSH server (sshd)", []string{"sshd"}},
	{"firewall", "Firewall (nftables)", []string{"nftables"}},
	{"network", "NetworkManager", []string{"NetworkManager"}},
	{"timesync", "Time synchronisation (systemd-timesyncd)", []string{"systemd-timesyncd"}},
}

var packageCatalog = map[string]string{
	"htop":  "htop",
	"vim":   "vim",
	"git":   "git",
	"tmux":  "tmux",
	"rsync": "rsync",
	"nfs":   "nfs-utils",
	"btop":  "btop",
}

var virtualizationPackages = []string{"libvirt", "qemu-base", "edk2-ovmf"}

func optionsCatalog() map[string]any {
	services := make([]map[string]any, 0, len(serviceCatalog))
	for _, svc := range serviceCatalog {
		services = append(services, map[string]any{"id": svc.ID, "label": svc.Label, "units": svc.Units})
	}
	packages := []map[string]any{}
	for id, pkg := range packageCatalog {
		packages = append(packages, map[string]any{"id": id, "package": pkg, "label": pkg})
	}
	return map[string]any{
		"modes": []map[string]any{
			{"id": "standard", "label": "Standard", "description": "Dashboard, Docker, SSH and firewall enabled."},
			{"id": "minimal", "label": "Minimal", "description": "Only the essentials; dashboard and Docker stay off unless you enable them below."},
			{"id": "custom", "label": "Custom", "description": "Every service and package below is chosen by hand."},
		},
		"filesystems": []string{"ext4", "btrfs", "xfs"},
		"storage": []map[string]any{
			{"id": "single", "label": "Single disk", "supported": true, "note": "One disk, GPT with EFI + root partitions (the installer default)."},
			{"id": "lvm", "label": "LVM", "supported": false, "note": "Not supported by this installer build."},
			{"id": "raid", "label": "RAID (mdadm)", "supported": false, "note": "Not supported by this installer build."},
			{"id": "zfs", "label": "ZFS", "supported": false, "note": "Not supported by this installer build."},
		},
		"services":       services,
		"packages":       packages,
		"virtualization": map[string]any{"packages": virtualizationPackages, "units": []string{"libvirtd"}},
	}
}

// mapRequest turns a wizard submission into an installer.Config. The
// returned cleanup removes the temporary SSH key file, if one was created;
// the password is never written to disk or logged.
func (s *Server) mapRequest(req Request) (installer.Config, func(), error) {
	noop := func() {}
	switch req.Mode {
	case "", "standard", "minimal", "custom":
	default:
		return installer.Config{}, noop, fmt.Errorf("installation mode %q must be standard, minimal or custom", req.Mode)
	}
	switch req.Storage {
	case "", "single":
	default:
		return installer.Config{}, noop, fmt.Errorf("storage mode %q is not supported by this installer build; choose Single disk", req.Storage)
	}

	cfg := s.opts.Defaults
	cfg.PayloadDir = s.opts.Payload
	if cfg.SwapGiB == 0 {
		cfg.SwapGiB = 2
	}
	cfg.TargetDisk = strings.TrimSpace(req.Disk)
	cfg.Hostname = strings.TrimSpace(req.Hostname)
	cfg.Domain = strings.TrimSpace(req.Domain)
	cfg.Locale = strings.TrimSpace(req.Locale)
	cfg.Timezone = strings.TrimSpace(req.Timezone)
	cfg.Filesystem = strings.ToLower(strings.TrimSpace(req.Filesystem))
	cfg.Username = strings.TrimSpace(req.Admin.Username)
	cfg.FullName = strings.TrimSpace(req.Admin.FullName)
	if cfg.FullName == "" {
		cfg.FullName = "DinhoOS Administrator"
	}
	cfg.Password = req.Admin.Password
	cfg.NetworkMode = strings.ToLower(strings.TrimSpace(req.Network.Mode))
	cfg.NetworkInterface = strings.TrimSpace(req.Network.Interface)
	cfg.StaticAddress = strings.TrimSpace(req.Network.Address)
	cfg.StaticGateway = strings.TrimSpace(req.Network.Gateway)
	for _, dns := range req.Network.DNS {
		if dns = strings.TrimSpace(dns); dns != "" {
			cfg.StaticDNS = append(cfg.StaticDNS, dns)
		}
	}

	disabled := map[string]bool{}
	for _, unit := range s.opts.Defaults.DisabledUnits {
		disabled[unit] = true
	}
	setDisabled := func(units []string, off bool) {
		for _, unit := range units {
			if off {
				disabled[unit] = true
			} else {
				delete(disabled, unit)
			}
		}
	}
	for _, svc := range serviceCatalog {
		if enabled, present := req.Services[svc.ID]; present {
			setDisabled(svc.Units, !enabled)
		}
	}
	// The Security step is authoritative for SSH and the firewall.
	if req.Security.SSH != nil {
		setDisabled([]string{"sshd"}, !*req.Security.SSH)
	}
	if req.Security.Firewall != nil {
		setDisabled([]string{"nftables"}, !*req.Security.Firewall)
	}
	for unit := range disabled {
		cfg.DisabledUnits = append(cfg.DisabledUnits, unit)
	}

	for _, id := range req.Packages {
		pkg, ok := packageCatalog[strings.TrimSpace(id)]
		if !ok {
			return installer.Config{}, noop, fmt.Errorf("unknown utility package %q; pick from the package catalog", id)
		}
		cfg.ExtraPackages = append(cfg.ExtraPackages, pkg)
	}
	if req.Virtualization {
		cfg.ExtraPackages = append(cfg.ExtraPackages, virtualizationPackages...)
		cfg.EnableExtraUnits = append(cfg.EnableExtraUnits, "libvirtd")
	}

	key := strings.TrimSpace(req.Admin.SSHKey)
	if key == "" {
		return cfg, noop, nil
	}
	if !strings.HasPrefix(key, "ssh-") && !strings.HasPrefix(key, "ecdsa-") && !strings.HasPrefix(key, "sk-") {
		return installer.Config{}, noop, fmt.Errorf("SSH key must be a public key starting with ssh-, ecdsa- or sk-")
	}
	dir, err := os.MkdirTemp("", "dinhoos-webinstall-*")
	if err != nil {
		return installer.Config{}, noop, fmt.Errorf("create temporary key directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	keyPath := filepath.Join(dir, "admin.pub")
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0o600); err != nil {
		cleanup()
		return installer.Config{}, noop, fmt.Errorf("write temporary SSH key: %w", err)
	}
	cfg.SSHKeyFile = keyPath
	return cfg, cleanup, nil
}
