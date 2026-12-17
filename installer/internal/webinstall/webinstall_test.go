package webinstall

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dinhoos/dinhoos/installer/internal/installer"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html>wizard</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{
		Addr:     "127.0.0.1:0",
		WebRoot:  root,
		Payload:  "/payload",
		Defaults: installer.Defaults(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func boolPtr(v bool) *bool { return &v }

func baseRequest() Request {
	var req Request
	req.Mode = "custom"
	req.Locale = "en_US.UTF-8"
	req.Timezone = "UTC"
	req.Disk = "/dev/sda"
	req.Filesystem = "btrfs"
	req.Storage = "single"
	req.Network.Mode = "static"
	req.Network.Interface = "ens3"
	req.Network.Address = "192.168.1.50/24"
	req.Network.Gateway = "192.168.1.1"
	req.Network.DNS = []string{"1.1.1.1"}
	req.Hostname = "dinhoos"
	req.Domain = "home.lan"
	req.Admin.Username = "admin"
	req.Admin.Password = "CorrectHorseBatteryStaple-42!"
	req.Security.SSH = boolPtr(false)
	req.Services = map[string]bool{"docker": false}
	req.Virtualization = true
	req.Packages = []string{"htop", "nfs"}
	return req
}

func TestMapRequestAppliesChoices(t *testing.T) {
	srv := testServer(t)
	cfg, cleanup, err := srv.mapRequest(baseRequest())
	defer cleanup()
	if err != nil {
		t.Fatalf("mapRequest: %v", err)
	}
	if cfg.Filesystem != "btrfs" || cfg.Domain != "home.lan" || cfg.NetworkMode != "static" {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	plan := strings.Join(installer.Plan(cfg), "\n")
	for _, want := range []string{"mkfs.btrfs", "htop", "nfs-utils", "libvirt", "static 192.168.1.50/24"} {
		if !strings.Contains(plan, want) {
			t.Fatalf("plan missing %q:\n%s", want, plan)
		}
	}
	if strings.Contains(plan, " sshd") {
		t.Fatalf("sshd should be disabled:\n%s", plan)
	}
	if !strings.Contains(plan, "libvirtd") {
		t.Fatalf("libvirtd should be enabled:\n%s", plan)
	}
}

func TestMapRequestRejectsUnsupportedStorageAndPackage(t *testing.T) {
	srv := testServer(t)
	req := baseRequest()
	req.Storage = "zfs"
	if _, _, err := srv.mapRequest(req); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported storage error, got %v", err)
	}
	req = baseRequest()
	req.Packages = []string{"evil-package"}
	if _, _, err := srv.mapRequest(req); err == nil {
		t.Fatal("expected unknown package error")
	}
}

func TestMapRequestWritesSSHKeyTempFile(t *testing.T) {
	srv := testServer(t)
	req := baseRequest()
	req.Admin.SSHKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA test@example"
	cfg, cleanup, err := srv.mapRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(cfg.SSHKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(body), "ssh-ed25519 ") {
		t.Fatalf("unexpected key body %q", body)
	}
	cleanup()
	if _, err := os.Stat(cfg.SSHKeyFile); !os.IsNotExist(err) {
		t.Fatalf("cleanup should remove temp key, stat err = %v", err)
	}
}

func TestInstallRejectsWrongConfirmation(t *testing.T) {
	srv := testServer(t)
	body, _ := json.Marshal(baseRequest())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/install", strings.NewReader(string(body))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing confirmation, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestValidateEndpointReturnsPlan(t *testing.T) {
	srv := testServer(t)
	body, _ := json.Marshal(baseRequest())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/validate", strings.NewReader(string(body))))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Valid    bool     `json:"valid"`
		Problems []string `json:"problems"`
		Plan     []string `json:"plan"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Plan) == 0 {
		t.Fatal("expected a plan")
	}
	if !resp.Valid && len(resp.Problems) == 0 {
		t.Fatal("invalid response must list problems")
	}
}

func TestParseHelpers(t *testing.T) {
	model, cpus := parseCPUInfo("processor\t: 0\nmodel name\t: Test CPU X\nprocessor\t: 1\n")
	if model != "Test CPU X" || cpus != 2 {
		t.Fatalf("cpuinfo: %q %d", model, cpus)
	}
	total, avail := parseMemInfo("MemTotal:       16384000 kB\nMemAvailable:    8192000 kB\n")
	if total != 16384000*1024 || avail != 8192000*1024 {
		t.Fatalf("meminfo: %d %d", total, avail)
	}
	if got := parseSecureBootValue([]byte{4, 0, 0, 0, 1}); got != "enabled" {
		t.Fatalf("secure boot: %s", got)
	}
	if got := normalizeLocale("en_US.utf8"); got != "en_US.UTF-8" {
		t.Fatalf("locale: %s", got)
	}
	if got := normalizeLocale("C.UTF-8"); got != "" {
		t.Fatalf("C locale must be filtered, got %q", got)
	}
}

func TestStaticFallbackAndStatus(t *testing.T) {
	srv := testServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/install", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "wizard") {
		t.Fatalf("expected SPA index, got %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/install/status", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"idle"`) {
		t.Fatalf("expected idle status, got %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/reboot", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("reboot before install must be 409, got %d", rec.Code)
	}
}
