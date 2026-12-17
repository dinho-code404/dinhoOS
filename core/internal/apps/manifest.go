// Package apps implements the DinhoOS application catalog and lifecycle.
//
// Manifests are declarative YAML. They cannot contain scripts, build
// instructions, host paths, or privileged mode. Docker Compose files are
// generated exclusively from validated manifest data.
package apps

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Manifest describes one installable application.
type Manifest struct {
	ID          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Version     string    `yaml:"version" json:"version"`
	Description string    `yaml:"description" json:"description"`
	Category    string    `yaml:"category" json:"category"`
	Icon        string    `yaml:"icon" json:"icon"`
	Website     string    `yaml:"website,omitempty" json:"website,omitempty"`
	Maintainer  string    `yaml:"maintainer,omitempty" json:"maintainer,omitempty"`
	MinDinhoOS  string    `yaml:"minDinhoOS,omitempty" json:"minDinhoOS,omitempty"`
	Notes       string    `yaml:"notes,omitempty" json:"notes,omitempty"`
	Services    []Service `yaml:"services" json:"services"`
}

// Service is one container in an application.
type Service struct {
	Name         string       `yaml:"name" json:"name"`
	Image        string       `yaml:"image" json:"image"`
	Command      []string     `yaml:"command,omitempty" json:"command,omitempty"`
	Ports        []Port       `yaml:"ports,omitempty" json:"ports,omitempty"`
	Volumes      []Volume     `yaml:"volumes,omitempty" json:"volumes,omitempty"`
	Env          []EnvVar     `yaml:"env,omitempty" json:"env,omitempty"`
	DependsOn    []string     `yaml:"dependsOn,omitempty" json:"dependsOn,omitempty"`
	Healthcheck  *Healthcheck `yaml:"healthcheck,omitempty" json:"healthcheck,omitempty"`
	CapAdd       []string     `yaml:"capAdd,omitempty" json:"capAdd,omitempty"`
	MemoryLimit  string       `yaml:"memoryLimit,omitempty" json:"memoryLimit,omitempty"`
	CPUs         float64      `yaml:"cpus,omitempty" json:"cpus,omitempty"`
	Restart      string       `yaml:"restart,omitempty" json:"restart,omitempty"`
	Hostname     string       `yaml:"hostname,omitempty" json:"hostname,omitempty"`
	ReadOnlyRoot bool         `yaml:"readOnlyRoot,omitempty" json:"readOnlyRoot,omitempty"`
}

// Port is a published container port.
type Port struct {
	Host      int    `yaml:"host" json:"host"`
	Container int    `yaml:"container" json:"container"`
	Protocol  string `yaml:"protocol,omitempty" json:"protocol"`
}

// Volume is a persistent bind mount. Socket volumes are a narrow exception
// for applications that must talk to a host daemon; only the Docker socket is
// supported and it is always mounted read-only.
type Volume struct {
	Name     string `yaml:"name" json:"name"`
	Path     string `yaml:"path" json:"path"`
	ReadOnly bool   `yaml:"readOnly,omitempty" json:"readOnly"`
	Socket   string `yaml:"socket,omitempty" json:"socket,omitempty"`
}

// EnvVar declares an environment variable. Values are collected once per
// unique name and shared between services.
type EnvVar struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Generate    string `yaml:"generate,omitempty" json:"generate,omitempty"` // password | token
	Required    bool   `yaml:"required,omitempty" json:"required"`
	Secret      bool   `yaml:"secret,omitempty" json:"secret"`
}

// Healthcheck mirrors Compose healthcheck fields.
type Healthcheck struct {
	Test        []string `yaml:"test" json:"test"`
	Interval    string   `yaml:"interval,omitempty" json:"interval,omitempty"`
	Timeout     string   `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Retries     int      `yaml:"retries,omitempty" json:"retries,omitempty"`
	StartPeriod string   `yaml:"startPeriod,omitempty" json:"startPeriod,omitempty"`
}

// Validation constants.
var (
	appIDRe      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	versionRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,47}$`)
	categoryRe   = regexp.MustCompile(`^[a-z][a-z-]{2,31}$`)
	serviceRe    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	envNameRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	volumeNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	imageRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9._-]{1,64})?(?:@sha256:[a-f0-9]{64})?$`)
	durationRe   = regexp.MustCompile(`^[0-9]{1,4}[smh]$`)
	memoryRe     = regexp.MustCompile(`^[0-9]{1,5}[bkmg]$`)
)

var allowedCaps = map[string]bool{
	"NET_ADMIN": true, "NET_RAW": true, "NET_BIND_SERVICE": true,
	"CHOWN": true, "SETUID": true, "SETGID": true, "SYS_NICE": true,
	"DAC_READ_SEARCH": true,
}

var allowedRestart = map[string]bool{"unless-stopped": true, "always": true, "on-failure": true}

// reservedPorts are never published by catalog applications.
var reservedPorts = map[int]string{
	80: "HTTP (Caddy)", 443: "HTTPS (Caddy)", 8080: "DinhoOS Core",
}

// Validate checks a manifest against the DinhoOS application contract.
func (m *Manifest) Validate() error {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	if !appIDRe.MatchString(m.ID) {
		add("id must match %s", appIDRe)
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 64 {
		add("name must be 1-64 characters")
	}
	if !versionRe.MatchString(m.Version) || m.Version == "latest" {
		add("version must be a pinned version string (not 'latest')")
	}
	if len(m.Description) < 10 || len(m.Description) > 400 {
		add("description must be 10-400 characters")
	}
	if !categoryRe.MatchString(m.Category) {
		add("category must be lowercase words with hyphens")
	}
	if !appIDRe.MatchString(m.Icon) && !regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`).MatchString(m.Icon) {
		add("icon must be a simple lowercase identifier")
	}
	if m.Website != "" && !strings.HasPrefix(m.Website, "https://") {
		add("website must be an https URL")
	}
	if len(m.Services) == 0 {
		add("at least one service is required")
	}
	if len(m.Services) > 6 {
		add("at most 6 services are supported")
	}

	serviceNames := map[string]bool{}
	hostPorts := map[string]bool{}
	envNames := map[string]bool{}
	for i, svc := range m.Services {
		prefix := fmt.Sprintf("services[%d]", i)
		if !serviceRe.MatchString(svc.Name) {
			add("%s.name is invalid", prefix)
		}
		if serviceNames[svc.Name] {
			add("%s.name is duplicated", prefix)
		}
		serviceNames[svc.Name] = true
		if !imageRe.MatchString(svc.Image) {
			add("%s.image is not a valid pinned image reference", prefix)
		}
		if !strings.Contains(svc.Image, ":") && !strings.Contains(svc.Image, "@sha256:") {
			add("%s.image must include an explicit version tag", prefix)
		}
		if len(svc.Command) > 16 {
			add("%s.command is too long", prefix)
		}
		for _, c := range svc.Command {
			if strings.ContainsRune(c, 0) || len(c) > 512 {
				add("%s.command contains an invalid argument", prefix)
			}
		}
		for _, p := range svc.Ports {
			if p.Host < 1 || p.Host > 65535 || p.Container < 1 || p.Container > 65535 {
				add("%s has an invalid port mapping", prefix)
			}
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			if proto != "tcp" && proto != "udp" {
				add("%s port protocol must be tcp or udp", prefix)
			}
			binding := fmt.Sprintf("%d/%s", p.Host, proto)
			if hostPorts[binding] {
				add("%s duplicates host port %d/%s", prefix, p.Host, proto)
			}
			hostPorts[binding] = true
			if reason, reserved := reservedPorts[p.Host]; reserved {
				add("%s host port %d is reserved for %s", prefix, p.Host, reason)
			}
		}
		volNames := map[string]bool{}
		for _, v := range svc.Volumes {
			if !volumeNameRe.MatchString(v.Name) {
				add("%s volume name %q is invalid", prefix, v.Name)
			}
			if volNames[v.Name] {
				add("%s volume %q is duplicated", prefix, v.Name)
			}
			volNames[v.Name] = true
			if v.Socket != "" {
				if v.Socket != "docker" {
					add("%s volume %q requests an unsupported host socket", prefix, v.Name)
				}
				if v.Path != "/var/run/docker.sock" {
					add("%s socket volume must target /var/run/docker.sock", prefix)
				}
				if !v.ReadOnly {
					add("%s socket volume must be read-only", prefix)
				}
				continue
			}
			if !filepath.IsAbs(v.Path) || strings.Contains(v.Path, "..") {
				add("%s volume path %q must be absolute and traversal-free", prefix, v.Path)
			}
			if v.Path == "/" {
				add("%s volume path must not be /", prefix)
			}
		}
		if len(svc.Volumes) > 8 {
			add("%s has too many volumes", prefix)
		}
		for _, e := range svc.Env {
			if !envNameRe.MatchString(e.Name) {
				add("%s env name %q is invalid", prefix, e.Name)
			}
			if e.Generate != "" && e.Generate != "password" && e.Generate != "token" {
				add("%s env %s has an invalid generator", prefix, e.Name)
			}
			if e.Generate != "" && e.Default != "" {
				add("%s env %s must not set both generate and default", prefix, e.Name)
			}
			if len(e.Default) > 512 {
				add("%s env %s default is too long", prefix, e.Name)
			}
			envNames[e.Name] = true
		}
		if len(svc.Env) > 20 {
			add("%s has too many environment variables", prefix)
		}
		if svc.Healthcheck != nil {
			hc := svc.Healthcheck
			if len(hc.Test) == 0 || (hc.Test[0] != "CMD" && hc.Test[0] != "CMD-SHELL") {
				add("%s healthcheck test must start with CMD or CMD-SHELL", prefix)
			}
			if hc.Interval != "" && !durationRe.MatchString(hc.Interval) {
				add("%s healthcheck interval is invalid", prefix)
			}
			if hc.Timeout != "" && !durationRe.MatchString(hc.Timeout) {
				add("%s healthcheck timeout is invalid", prefix)
			}
			if hc.StartPeriod != "" && !durationRe.MatchString(hc.StartPeriod) {
				add("%s healthcheck startPeriod is invalid", prefix)
			}
			if hc.Retries < 0 || hc.Retries > 10 {
				add("%s healthcheck retries must be 0-10", prefix)
			}
		}
		if len(svc.CapAdd) > 4 {
			add("%s has too many capabilities", prefix)
		}
		for _, c := range svc.CapAdd {
			if !allowedCaps[c] {
				add("%s capability %q is not allowed", prefix, c)
			}
		}
		if svc.MemoryLimit != "" && !memoryRe.MatchString(strings.ToLower(svc.MemoryLimit)) {
			add("%s memoryLimit must look like 512m", prefix)
		}
		if svc.CPUs < 0 || svc.CPUs > 8 {
			add("%s cpus must be between 0 and 8", prefix)
		}
		if svc.Restart != "" && !allowedRestart[svc.Restart] {
			add("%s restart policy is not allowed", prefix)
		}
		if svc.Hostname != "" && !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,62}$`).MatchString(svc.Hostname) {
			add("%s hostname is invalid", prefix)
		}
		for _, dep := range svc.DependsOn {
			if !containsService(m.Services, dep) {
				add("%s depends on unknown service %q", prefix, dep)
			}
		}
	}
	if len(envNames) > 24 {
		add("at most 24 unique environment variables are supported")
	}
	if err := detectDependencyCycle(m.Services); err != nil {
		add("%s", err.Error())
	}
	if len(problems) > 0 {
		return fmt.Errorf("manifest %q: %s", m.ID, strings.Join(problems, "; "))
	}
	return nil
}

func containsService(services []Service, name string) bool {
	for _, s := range services {
		if s.Name == name {
			return true
		}
	}
	return false
}

func detectDependencyCycle(services []Service) error {
	graph := map[string][]string{}
	for _, s := range services {
		graph[s.Name] = s.DependsOn
	}
	const (
		white = 0
		grey  = 1
		black = 2
	)
	color := map[string]int{}
	var visit func(string) error
	visit = func(n string) error {
		switch color[n] {
		case grey:
			return fmt.Errorf("service dependency cycle detected at %q", n)
		case black:
			return nil
		}
		color[n] = grey
		for _, dep := range graph[n] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		color[n] = black
		return nil
	}
	names := make([]string, 0, len(graph))
	for n := range graph {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := visit(n); err != nil {
			return err
		}
	}
	return nil
}

// UniqueEnv returns merged environment declarations by name, preserving the
// order of first appearance.
func (m *Manifest) UniqueEnv() []EnvVar {
	seen := map[string]bool{}
	var out []EnvVar
	for _, svc := range m.Services {
		for _, e := range svc.Env {
			if seen[e.Name] {
				continue
			}
			seen[e.Name] = true
			out = append(out, e)
		}
	}
	return out
}

// ErrInvalidManifest wraps validation errors.
var ErrInvalidManifest = errors.New("invalid application manifest")
