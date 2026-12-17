package apps

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// composeProject builds a Compose specification from a validated manifest.
// The output contains no user-controlled host paths: volumes are mapped under
// the application's managed data directory by the caller.
type composeProject struct {
	Name     string                    `yaml:"name"`
	Services map[string]composeService `yaml:"services"`
}

type composeService struct {
	Image         string            `yaml:"image"`
	ContainerName string            `yaml:"container_name"`
	Restart       string            `yaml:"restart"`
	Command       []string          `yaml:"command,omitempty"`
	Ports         []string          `yaml:"ports,omitempty"`
	Volumes       []string          `yaml:"volumes,omitempty"`
	Environment   []string          `yaml:"environment,omitempty"`
	DependsOn     map[string]dependsOn `yaml:"depends_on,omitempty"`
	Healthcheck   *composeHealth    `yaml:"healthcheck,omitempty"`
	CapAdd        []string          `yaml:"cap_add,omitempty"`
	MemLimit      string            `yaml:"mem_limit,omitempty"`
	CPUs          float64           `yaml:"cpus,omitempty"`
	Hostname      string            `yaml:"hostname,omitempty"`
	ReadOnly      bool              `yaml:"read_only,omitempty"`
	SecurityOpt   []string          `yaml:"security_opt,omitempty"`
	Labels        map[string]string `yaml:"labels,omitempty"`
	StopGrace     string            `yaml:"stop_grace_period,omitempty"`
}

type dependsOn struct {
	Condition string `yaml:"condition"`
}

type composeHealth struct {
	Test        []string `yaml:"test"`
	Interval    string   `yaml:"interval,omitempty"`
	Timeout     string   `yaml:"timeout,omitempty"`
	Retries     int      `yaml:"retries,omitempty"`
	StartPeriod string   `yaml:"start_period,omitempty"`
}

// GenerateCompose renders compose.yaml and returns its bytes.
// appDir is the application's managed directory (trusted, generated).
func GenerateCompose(m *Manifest, appDir string) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	project := composeProject{
		Name:     "dinhoos-" + m.ID,
		Services: map[string]composeService{},
	}
	for _, svc := range m.Services {
		cs := composeService{
			Image:         svc.Image,
			ContainerName: fmt.Sprintf("dinhoos-%s-%s", m.ID, svc.Name),
			Restart:       svc.Restart,
			Command:       svc.Command,
			Hostname:      svc.Hostname,
			ReadOnly:      svc.ReadOnlyRoot,
			MemLimit:      strings.ToLower(svc.MemoryLimit),
			CPUs:          svc.CPUs,
			CapAdd:        svc.CapAdd,
			Labels: map[string]string{
				"io.dinhoos.managed": "true",
				"io.dinhoos.app":     m.ID,
				"io.dinhoos.version": m.Version,
			},
			SecurityOpt: []string{"no-new-privileges:true"},
			StopGrace:   "30s",
		}
		if cs.Restart == "" {
			cs.Restart = "unless-stopped"
		}
		for _, p := range svc.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			cs.Ports = append(cs.Ports, fmt.Sprintf("%d:%d/%s", p.Host, p.Container, proto))
		}
		// Deterministic volume and environment ordering.
		vols := append([]Volume(nil), svc.Volumes...)
		sort.Slice(vols, func(i, j int) bool { return vols[i].Name < vols[j].Name })
		for _, v := range vols {
			var host string
			if v.Socket != "" {
				host = "/var/run/docker.sock"
			} else {
				host = filepath.Join(appDir, "data", svc.Name, v.Name)
			}
			spec := host + ":" + v.Path
			if v.ReadOnly {
				spec += ":ro"
			}
			cs.Volumes = append(cs.Volumes, spec)
		}
		envs := append([]EnvVar(nil), svc.Env...)
		sort.Slice(envs, func(i, j int) bool { return envs[i].Name < envs[j].Name })
		for _, e := range envs {
			// Compose interpolates these from the mode-0600 .env file.
			cs.Environment = append(cs.Environment, e.Name+"=${"+e.Name+"}")
		}
		if len(svc.DependsOn) > 0 {
			cs.DependsOn = map[string]dependsOn{}
			for _, dep := range svc.DependsOn {
				cs.DependsOn[dep] = dependsOn{Condition: "service_started"}
			}
		}
		if svc.Healthcheck != nil {
			cs.Healthcheck = &composeHealth{
				Test:        svc.Healthcheck.Test,
				Interval:    svc.Healthcheck.Interval,
				Timeout:     svc.Healthcheck.Timeout,
				Retries:     svc.Healthcheck.Retries,
				StartPeriod: svc.Healthcheck.StartPeriod,
			}
		}
		project.Services[svc.Name] = cs
	}
	return yaml.Marshal(project)
}
