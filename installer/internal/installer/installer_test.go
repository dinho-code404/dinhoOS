package installer

import (
	"os"
	"strings"
	"testing"
)

type fakeProbe struct {
	efi     bool
	devices map[string]BlockDevice
	mounts  []string
	exists  map[string]bool
	files   map[string][]byte
}

func (f fakeProbe) IsEFI() bool { return f.efi }
func (f fakeProbe) BlockDevice(path string) (BlockDevice, error) {
	dev, ok := f.devices[path]
	if !ok {
		return BlockDevice{}, os.ErrNotExist
	}
	return dev, nil
}
func (f fakeProbe) MountedSources() ([]string, error) { return f.mounts, nil }
func (f fakeProbe) Exists(path string) bool {
	if f.exists == nil {
		return false
	}
	return f.exists[path]
}
func (f fakeProbe) ReadFile(path string) ([]byte, error) {
	if f.files == nil {
		return nil, os.ErrNotExist
	}
	b, ok := f.files[path]
	if !ok {
		return nil, os.ErrNotExist
	}
	return b, nil
}

func baseConfig() Config {
	return Config{
		TargetDisk: "/dev/sda",
		Hostname:   "dinhoos",
		Timezone:   "UTC",
		Locale:     "en_US.UTF-8",
		Username:   "admin",
		FullName:   "DinhoOS Administrator",
		Password:   "CorrectHorseBatteryStaple-42!",
		SwapGiB:    2,
		PayloadDir: "/payload",
	}
}

func baseProbe() fakeProbe {
	return fakeProbe{
		efi: true,
		devices: map[string]BlockDevice{
			"/dev/sda": {Path: "/dev/sda", Size: 256 << 30},
		},
		exists: map[string]bool{
			"/usr/share/zoneinfo/UTC": true,
			"/payload/manifest.json":  true,
		},
	}
}

func TestValidateConfigOK(t *testing.T) {
	cfg := baseConfig()
	p := baseProbe()
	if err := ValidateConfig(cfg, p); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestValidateConfigRejectsNonUEFI(t *testing.T) {
	cfg := baseConfig()
	p := baseProbe()
	p.efi = false
	if err := ValidateConfig(cfg, p); err == nil || !strings.Contains(err.Error(), "UEFI") {
		t.Fatalf("expected UEFI error, got %v", err)
	}
}

func TestValidateConfigRejectsSmallDisk(t *testing.T) {
	cfg := baseConfig()
	p := baseProbe()
	p.devices["/dev/sda"] = BlockDevice{Path: "/dev/sda", Size: 8 << 30}
	if err := ValidateConfig(cfg, p); err == nil || !strings.Contains(err.Error(), "at least") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestValidateConfigRejectsMountedTarget(t *testing.T) {
	cfg := baseConfig()
	p := baseProbe()
	p.mounts = []string{"/dev/sda2"}
	if err := ValidateConfig(cfg, p); err == nil || !strings.Contains(err.Error(), "mounted") {
		t.Fatalf("expected mounted error, got %v", err)
	}
}

func TestValidateConfigRejectsMissingPayloadManifest(t *testing.T) {
	cfg := baseConfig()
	p := baseProbe()
	p.exists["/payload/manifest.json"] = false
	if err := ValidateConfig(cfg, p); err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("expected manifest error, got %v", err)
	}
}

func TestPlanReflectsFilesystemUnitsAndPackages(t *testing.T) {
	cfg := baseConfig()
	cfg.Filesystem = "xfs"
	cfg.DisabledUnits = []string{"sshd"}
	cfg.ExtraPackages = []string{"htop"}
	plan := strings.Join(Plan(cfg), "\n")
	for _, want := range []string{"mkfs.xfs", "htop"} {
		if !strings.Contains(plan, want) {
			t.Fatalf("plan missing %q:\n%s", want, plan)
		}
	}
	if strings.Contains(plan, " sshd") {
		t.Fatalf("sshd should be disabled:\n%s", plan)
	}
}

func TestValidateRejectsBadStaticNetwork(t *testing.T) {
	cfg := baseConfig()
	cfg.NetworkMode = "static"
	cfg.NetworkInterface = "ens3"
	cfg.StaticAddress = "not-an-ip"
	cfg.StaticGateway = "also-not"
	if err := ValidateConfig(cfg, baseProbe()); err == nil || !strings.Contains(err.Error(), "static address") {
		t.Fatalf("expected static address error, got %v", err)
	}
}

func TestValidateRejectsBadDomainAndFilesystem(t *testing.T) {
	cfg := baseConfig()
	cfg.Domain = "-bad-.lan"
	cfg.Filesystem = "ntfs"
	err := ValidateConfig(cfg, baseProbe())
	if err == nil || !strings.Contains(err.Error(), "domain") || !strings.Contains(err.Error(), "filesystem") {
		t.Fatalf("expected domain+filesystem errors, got %v", err)
	}
}

func TestIsPartitionOf(t *testing.T) {
	if !isPartitionOf("/dev/sda1", "/dev/sda") {
		t.Fatal("expected partition match")
	}
	if isPartitionOf("/dev/sda", "/dev/sda") {
		t.Fatal("did not expect whole disk to be partition")
	}
	if isPartitionOf("/dev/sdab1", "/dev/sda") {
		t.Fatal("did not expect /dev/sdab1 to match /dev/sda")
	}
	if !isPartitionOf("/dev/nvme0n1p1", "/dev/nvme0n1") {
		t.Fatal("expected nvme partition match")
	}
}

func TestPartitionPath(t *testing.T) {
	if got := PartitionPath("/dev/sda", 1); got != "/dev/sda1" {
		t.Fatalf("unexpected %s", got)
	}
	if got := PartitionPath("/dev/nvme0n1", 2); got != "/dev/nvme0n1p2" {
		t.Fatalf("unexpected %s", got)
	}
}

func TestCheckPassword(t *testing.T) {
	if err := CheckPassword("short", "admin"); err == nil {
		t.Fatal("expected short password to fail")
	}
	if err := CheckPassword("alllowercasewords", "admin"); err == nil {
		t.Fatal("expected weak password to fail")
	}
	if err := CheckPassword("AdminPassword1234", "admin"); err == nil {
		t.Fatal("expected password containing username to fail")
	}
	if err := CheckPassword("CorrectHorseBatteryStaple-42!", "admin"); err != nil {
		t.Fatalf("expected strong password to pass, got %v", err)
	}
}

func TestPlanContainsCoreSteps(t *testing.T) {
	cfg := baseConfig()
	steps := Plan(cfg)
	joined := strings.Join(steps, "\n")
	for _, want := range []string{"sgdisk --zap-all /dev/sda", "mkfs.fat", "mkfs.ext4", "pacstrap -K", "bootctl --esp-path=/boot install", "systemctl enable"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("plan missing %q", want)
		}
	}
}
