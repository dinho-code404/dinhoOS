package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func baseManifest() Manifest {
	return Manifest{
		ID:          "demo-app",
		Name:        "Demo App",
		Version:     "1.4.2",
		Description: "A demonstration application used by unit tests.",
		Category:    "productivity",
		Icon:        "demo",
		Website:     "https://example.org/demo",
		Services: []Service{{
			Name:  "web",
			Image: "ghcr.io/example/demo:1.4.2",
			Ports: []Port{{Host: 9080, Container: 8080}},
			Volumes: []Volume{
				{Name: "config", Path: "/config"},
				{Name: "data", Path: "/data", ReadOnly: true},
			},
			Env: []EnvVar{
				{Name: "DEMO_PASSWORD", Generate: "password", Secret: true},
				{Name: "TZ", Default: "UTC"},
			},
			Healthcheck: &Healthcheck{Test: []string{"CMD", "curl", "-f", "http://localhost:8080"}, Interval: "30s", Timeout: "5s", Retries: 3},
			MemoryLimit: "512m",
			CPUs:        1.5,
		}},
	}
}

func TestValidManifest(t *testing.T) {
	m := baseManifest()
	if err := m.Validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestManifestRejections(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Manifest)
	}{
		{"missing id", func(m *Manifest) { m.ID = "" }},
		{"latest tag", func(m *Manifest) { m.Version = "latest" }},
		{"unpinned image", func(m *Manifest) { m.Services[0].Image = "nginx" }},
		{"host path traversal", func(m *Manifest) { m.Services[0].Volumes[0].Path = "/data/../../etc" }},
		{"relative host path", func(m *Manifest) { m.Services[0].Volumes[0].Path = "relative/path" }},
		{"root mount", func(m *Manifest) { m.Services[0].Volumes[0].Path = "/" }},
		{"reserved port", func(m *Manifest) { m.Services[0].Ports[0].Host = 8080 }},
		{"duplicate host port", func(m *Manifest) {
			m.Services[0].Ports = append(m.Services[0].Ports, Port{Host: 9080, Container: 9090})
		}},
		{"invalid capability", func(m *Manifest) { m.Services[0].CapAdd = []string{"SYS_ADMIN"} }},
		{"invalid restart", func(m *Manifest) { m.Services[0].Restart = "no" }},
		{"both generate and default", func(m *Manifest) { m.Services[0].Env[0].Default = "x" }},
		{"dependency cycle", func(m *Manifest) {
			m.Services = append(m.Services, Service{
				Name: "worker", Image: "ghcr.io/example/demo:1.4.2", DependsOn: []string{"web"},
			})
			m.Services[0].DependsOn = []string{"worker"}
		}},
		{"unknown dependency", func(m *Manifest) { m.Services[0].DependsOn = []string{"ghost"} }},
		{"duplicate service", func(m *Manifest) {
			m.Services = append(m.Services, m.Services[0])
		}},
		{"bad healthcheck", func(m *Manifest) { m.Services[0].Healthcheck = &Healthcheck{Test: []string{"curl"}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := baseManifest()
			tc.mutate(&m)
			if err := m.Validate(); err == nil {
				t.Fatalf("expected %s to be rejected", tc.name)
			}
		})
	}
}

func TestGenerateCompose(t *testing.T) {
	m := baseManifest()
	dir := "/var/lib/dinhoos/apps/demo-app"
	out, err := GenerateCompose(&m, dir)
	if err != nil {
		t.Fatalf("GenerateCompose: %v", err)
	}
	var doc struct {
		Name     string `yaml:"name"`
		Services map[string]struct {
			Image         string            `yaml:"image"`
			ContainerName string            `yaml:"container_name"`
			Restart       string            `yaml:"restart"`
			Ports         []string          `yaml:"ports"`
			Volumes       []string          `yaml:"volumes"`
			Environment   []string          `yaml:"environment"`
			SecurityOpt   []string          `yaml:"security_opt"`
			Labels        map[string]string `yaml:"labels"`
			MemLimit      string            `yaml:"mem_limit"`
			CPUs          float64           `yaml:"cpus"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("generated compose is not valid YAML: %v", err)
	}
	if doc.Name != "dinhoos-demo-app" {
		t.Fatalf("project name = %q", doc.Name)
	}
	svc, ok := doc.Services["web"]
	if !ok {
		t.Fatal("service web missing")
	}
	if svc.ContainerName != "dinhoos-demo-app-web" {
		t.Fatalf("container name = %q", svc.ContainerName)
	}
	if svc.Restart != "unless-stopped" {
		t.Fatalf("default restart policy = %q", svc.Restart)
	}
	if len(svc.Ports) != 1 || svc.Ports[0] != "9080:8080/tcp" {
		t.Fatalf("ports = %v", svc.Ports)
	}
	for _, v := range svc.Volumes {
		if !strings.HasPrefix(v, filepath.Join(dir, "data", "web")+string(filepath.Separator)) {
			t.Fatalf("volume %q is not confined to the app data directory", v)
		}
	}
	if svc.Labels["io.dinhoos.managed"] != "true" || svc.Labels["io.dinhoos.app"] != "demo-app" {
		t.Fatalf("missing managed labels: %v", svc.Labels)
	}
	if len(svc.SecurityOpt) != 1 || svc.SecurityOpt[0] != "no-new-privileges:true" {
		t.Fatalf("security options = %v", svc.SecurityOpt)
	}
	if svc.MemLimit != "512m" || svc.CPUs != 1.5 {
		t.Fatalf("resource limits = %q, %v", svc.MemLimit, svc.CPUs)
	}
	found := false
	for _, e := range svc.Environment {
		if e == "DEMO_PASSWORD=${DEMO_PASSWORD}" {
			found = true
		}
		if strings.Contains(e, "hunter2") {
			t.Fatal("literal secret leaked into compose file")
		}
	}
	if !found {
		t.Fatalf("generated environment does not reference the env file: %v", svc.Environment)
	}
}

func TestComposeIsDeterministic(t *testing.T) {
	m := baseManifest()
	m.Services[0].Volumes = []Volume{
		{Name: "zeta", Path: "/z"},
		{Name: "alpha", Path: "/a"},
	}
	first, err := GenerateCompose(&m, "/data/demo")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		next, err := GenerateCompose(&m, "/data/demo")
		if err != nil {
			t.Fatal(err)
		}
		if string(first) != string(next) {
			t.Fatal("compose output is not deterministic")
		}
	}
}

func TestLoadCatalog(t *testing.T) {
	dir := t.TempDir()
	m := baseManifest()
	data, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "demo.yaml"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// An invalid file must be reported but not disable the catalog.
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("id: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadCatalog(dir)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	if len(c.List()) != 1 {
		t.Fatalf("catalog size = %d", len(c.List()))
	}
	if len(c.LoadErrors()) != 1 {
		t.Fatalf("expected one load error, got %v", c.LoadErrors())
	}
	if _, ok := c.Get("demo-app"); !ok {
		t.Fatal("manifest not found by id")
	}
	if c.Hash("demo-app") == "" {
		t.Fatal("manifest hash missing")
	}
}

func TestLoadCatalogRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	raw := "id: demo-app\nname: Demo\nversion: '1.0.0'\ndescription: A demonstration application for tests.\ncategory: tools\nicon: demo\nprivileged: true\nservices:\n  - name: web\n    image: nginx:1.27\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.yaml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCatalog(dir); err == nil {
		t.Fatal("catalog with unknown field should not load")
	}
}

func TestResolveEnv(t *testing.T) {
	m := baseManifest()
	values, err := resolveEnv(&m, map[string]string{"DEMO_PASSWORD": "provided-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if values["DEMO_PASSWORD"] != "provided-secret" {
		t.Fatal("provided secret was not used")
	}
	if values["TZ"] != "UTC" {
		t.Fatalf("default was not applied: %q", values["TZ"])
	}
	generated, err := resolveEnv(&m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(generated["DEMO_PASSWORD"]) < 16 {
		t.Fatal("generated password is too short")
	}
	if strings.ContainsAny(generated["DEMO_PASSWORD"], "\n\r\x00") {
		t.Fatal("generated password contains control characters")
	}
	m.Services[0].Env = append(m.Services[0].Env, EnvVar{Name: "REQUIRED_VALUE", Required: true})
	if _, err := resolveEnv(&m, nil); err == nil {
		t.Fatal("missing required environment variable was accepted")
	}
}

func TestQuoteEnv(t *testing.T) {
	if got := quoteEnv("plain-value"); got != "plain-value" {
		t.Fatalf("plain value quoted unexpectedly: %q", got)
	}
	quoted := quoteEnv(`pa$$ word"x`)
	if !strings.HasPrefix(quoted, `"`) || !strings.HasSuffix(quoted, `"`) {
		t.Fatalf("special value not quoted: %q", quoted)
	}
	if !strings.Contains(quoted, "$$$$") {
		t.Fatalf("dollar sign not escaped for compose interpolation: %q", quoted)
	}
}
