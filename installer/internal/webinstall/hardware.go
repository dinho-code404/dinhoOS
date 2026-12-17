package webinstall

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Hardware is the real machine inventory shown in wizard step 03. Every
// field is read from /proc, /sys or a system tool on the machine running
// the installer; nothing is invented when a probe fails (zero values and
// empty lists are returned instead).
type Hardware struct {
	Hostname          string   `json:"hostname"`
	CPUModel          string   `json:"cpuModel"`
	LogicalCPUs       int      `json:"logicalCpus"`
	RAMTotalBytes     uint64   `json:"ramTotalBytes"`
	RAMAvailableBytes uint64   `json:"ramAvailableBytes"`
	Firmware          string   `json:"firmware"`
	SecureBoot        string   `json:"secureBoot"`
	GPUs              []string `json:"gpus"`
	Disks             []Disk   `json:"disks"`
	Network           []Iface  `json:"network"`
}

// Disk is one whole block device usable as an installation target.
type Disk struct {
	Path        string `json:"path"`
	SizeBytes   uint64 `json:"sizeBytes"`
	Model       string `json:"model"`
	Rotational  bool   `json:"rotational"`
	Mounted     bool   `json:"mounted"`
	MountedFrom string `json:"mountedFrom,omitempty"`
	MinSize     bool   `json:"meetsMinimumSize"`
	MinSizeText string `json:"-"`
}

// Iface is one network interface of the live system.
type Iface struct {
	Name     string   `json:"name"`
	MAC      string   `json:"mac"`
	Driver   string   `json:"driver,omitempty"`
	Wireless bool     `json:"wireless"`
	Loopback bool     `json:"loopback"`
	Up       bool     `json:"up"`
	IPv4     []string `json:"ipv4"`
	IPv6     []string `json:"ipv6"`
}

const minDiskBytes = 16 << 30

func detectHardware() Hardware {
	hw := Hardware{Firmware: "BIOS (legacy)", SecureBoot: "unknown", GPUs: []string{}}
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		hw.CPUModel, hw.LogicalCPUs = parseCPUInfo(string(data))
	}
	if hw.LogicalCPUs == 0 {
		hw.LogicalCPUs = runtime.NumCPU()
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		hw.RAMTotalBytes, hw.RAMAvailableBytes = parseMemInfo(string(data))
	}
	if _, err := os.Stat("/sys/firmware/efi"); err == nil {
		hw.Firmware = "UEFI"
	}
	hw.SecureBoot = detectSecureBoot()
	hw.GPUs = detectGPUs()
	hw.Disks = detectDisks()
	hw.Network, _ = detectNetwork()
	if name, err := os.Hostname(); err == nil {
		hw.Hostname = name
	}
	return hw
}

// parseCPUInfo extracts the model name and processor count from cpuinfo.
func parseCPUInfo(data string) (string, int) {
	model := ""
	count := 0
	for _, line := range strings.Split(data, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "model name", "Model", "cpu model":
			if model == "" {
				model = value
			}
		case "processor":
			count++
		}
	}
	return model, count
}

// parseMemInfo returns MemTotal and MemAvailable in bytes.
func parseMemInfo(data string) (uint64, uint64) {
	var total, avail uint64
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = kb * 1024
		case "MemAvailable:":
			avail = kb * 1024
		}
	}
	return total, avail
}

// parseSecureBootValue interprets the last byte of the SecureBoot efivar:
// 1 means enabled, 0 means disabled.
func parseSecureBootValue(data []byte) string {
	if len(data) == 0 {
		return "unknown"
	}
	switch data[len(data)-1] {
	case 1:
		return "enabled"
	case 0:
		return "disabled"
	default:
		return "unknown"
	}
}

func detectSecureBoot() string {
	// Preferred: mokutil, when installed on the live system.
	if out, err := exec.Command("mokutil", "--sb-state").Output(); err == nil {
		text := strings.ToLower(string(out))
		switch {
		case strings.Contains(text, "enabled"):
			return "enabled"
		case strings.Contains(text, "disabled"):
			return "disabled"
		}
	}
	entries, _ := filepath.Glob("/sys/firmware/efi/efivars/SecureBoot-*")
	for _, entry := range entries {
		if data, err := os.ReadFile(entry); err == nil {
			return parseSecureBootValue(data)
		}
	}
	return "unknown"
}

func detectGPUs() []string {
	var gpus []string
	if out, err := exec.Command("lspci").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "3d controller") || strings.Contains(lower, "display controller") ||
				(strings.Contains(lower, "vga") && !strings.Contains(lower, "non-vga")) {
				gpus = append(gpus, strings.TrimSpace(line))
			}
		}
	}
	if len(gpus) > 0 {
		return gpus
	}
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]*")
	for _, card := range cards {
		vendor := readTrim(filepath.Join(card, "device/vendor"))
		device := readTrim(filepath.Join(card, "device/device"))
		if vendor != "" || device != "" {
			gpus = append(gpus, fmt.Sprintf("GPU %s:%s", vendor, device))
		}
	}
	sort.Strings(gpus)
	return gpus
}

func readTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func detectDisks() []Disk {
	mounts := parseMounts()
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return []Disk{}
	}
	var disks []Disk
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") {
			continue
		}
		path := "/dev/" + name
		sectors, _ := strconv.ParseUint(readTrim(filepath.Join("/sys/block", name, "size")), 10, 64)
		rotational := readTrim(filepath.Join("/sys/block", name, "queue/rotational")) == "1"
		model := readTrim(filepath.Join("/sys/block", name, "device/model"))
		if model == "" {
			model = readTrim(filepath.Join("/sys/block", name, "device/name"))
		}
		disk := Disk{
			Path:       path,
			SizeBytes:  sectors * 512,
			Model:      model,
			Rotational: rotational,
			MinSize:    sectors*512 >= minDiskBytes,
		}
		for _, src := range mounts {
			if isPartitionOfDevice(src, path) {
				disk.Mounted = true
				disk.MountedFrom = src
				break
			}
		}
		disks = append(disks, disk)
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].Path < disks[j].Path })
	if disks == nil {
		disks = []Disk{}
	}
	return disks
}

func parseMounts() []string {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	var sources []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			sources = append(sources, fields[0])
		}
	}
	return sources
}

func isPartitionOfDevice(source, disk string) bool {
	if source == disk {
		return true
	}
	if !strings.HasPrefix(source, disk) {
		return false
	}
	rest := strings.TrimPrefix(source, disk)
	rest = strings.TrimPrefix(rest, "p")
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

func detectNetwork() ([]Iface, string) {
	ifaces, err := netInterfaces()
	if err != nil {
		return []Iface{}, ""
	}
	return ifaces, defaultRoute()
}

func defaultRoute() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] != "Iface" && fields[1] == "00000000" {
			// Destination is 0.0.0.0 (little-endian hex in /proc/net/route).
			if len(fields) >= 8 {
				return hexIP(fields[2]) + " via " + fields[0]
			}
			return fields[0]
		}
	}
	return ""
}

func hexIP(hexValue string) string {
	v, err := strconv.ParseUint(hexValue, 16, 32)
	if err != nil {
		return hexValue
	}
	return fmt.Sprintf("%d.%d.%d.%d", byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// detectLocales lists locales the live system knows (locale -a). When that
// command is unavailable it falls back to a small built-in catalog of
// locales the installer can generate inside the target (glibc ships their
// sources); the source field says which list was used.
func detectLocales() ([]string, string) {
	if out, err := exec.Command("locale", "-a").Output(); err == nil {
		var locales []string
		seen := map[string]bool{}
		for _, line := range strings.Split(string(out), "\n") {
			loc := normalizeLocale(strings.TrimSpace(line))
			if loc != "" && !seen[loc] {
				seen[loc] = true
				locales = append(locales, loc)
			}
		}
		if len(locales) > 0 {
			sort.Strings(locales)
			return locales, "system (locale -a)"
		}
	}
	return []string{
		"en_US.UTF-8", "en_GB.UTF-8", "uz_UZ.UTF-8", "ru_RU.UTF-8",
		"tr_TR.UTF-8", "kk_KZ.UTF-8", "az_AZ.UTF-8", "tg_TJ.UTF-8",
		"ky_KG.UTF-8", "de_DE.UTF-8",
	}, "built-in catalog (locale -a unavailable)"
}

func normalizeLocale(raw string) string {
	if raw == "" || raw == "C" || raw == "POSIX" {
		return ""
	}
	raw = strings.ReplaceAll(raw, ".utf8", ".UTF-8")
	raw = strings.ReplaceAll(raw, ".UTF8", ".UTF-8")
	// Keep only the xx_XX.UTF-8 shape the installer validates.
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 || parts[1] != "UTF-8" {
		return ""
	}
	langRegion := parts[0]
	lang, region, found := strings.Cut(langRegion, "_")
	if !found || len(lang) < 2 || len(lang) > 3 || len(region) != 2 {
		return ""
	}
	return raw
}

var skipZoneDirs = map[string]bool{
	"posix": true, "right": true, "Etc": false,
}

// detectTimezones walks /usr/share/zoneinfo on the live system.
func detectTimezones() ([]string, string) {
	root := "/usr/share/zoneinfo"
	var zones []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil || rel == "." {
			return nil
		}
		if info.IsDir() {
			if skipZoneDirs[rel] {
				return filepath.SkipDir
			}
			return nil
		}
		switch rel {
		case "localtime", "posixrules", "zone.tab", "zone1979.tab", "zonenow.tab", "leapseconds", "leap-seconds.list", "tzdata.zi", "README":
			return nil
		}
		if strings.HasSuffix(rel, ".tab") || strings.Contains(rel, "/") && strings.HasPrefix(rel, "posix/") {
			return nil
		}
		zones = append(zones, filepath.ToSlash(rel))
		return nil
	})
	if err != nil || len(zones) == 0 {
		return []string{"UTC"}, "built-in fallback (zoneinfo directory unreadable)"
	}
	sort.Strings(zones)
	return zones, "system (/usr/share/zoneinfo)"
}
