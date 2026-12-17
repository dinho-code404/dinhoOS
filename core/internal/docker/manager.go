// Package docker integrates with the local Docker Engine via its CLI.
//
// The CLI is used deliberately instead of a daemon SDK: arguments are fixed,
// no shell is involved, and the same code path works for operators debugging
// the host. Output is parsed strictly and errors are surfaced, never hidden.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/platform"
)

// ErrUnavailable indicates Docker is not installed or the daemon is stopped.
var ErrUnavailable = errors.New("docker is not available")

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// Manager wraps Docker CLI operations.
type Manager struct {
	runner *platform.ExecRunner
	logger *slog.Logger
	now    func() time.Time
}

// New creates a Docker manager.
func New(runner *platform.ExecRunner, logger *slog.Logger) *Manager {
	return &Manager{runner: runner, logger: logger, now: func() time.Time { return time.Now().UTC() }}
}

// Available returns the Docker server version.
func (m *Manager) Available(ctx context.Context) (string, bool) {
	if !m.runner.Available("docker") {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	res, err := m.runner.Run(ctx, "docker", "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return "", false
	}
	v := strings.TrimSpace(res.Stdout)
	return v, v != ""
}

// Port is an exposed container port.
type Port struct {
	IP        string `json:"ip,omitempty"`
	Private   int    `json:"private"`
	Public    int    `json:"public,omitempty"`
	Protocol  string `json:"protocol"`
}

// Container is a Docker container summary.
type Container struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	State      string            `json:"state"`
	Status     string            `json:"status"`
	CreatedAt  string            `json:"createdAt"`
	Ports      string            `json:"ports,omitempty"`
	Project    string            `json:"project,omitempty"`
	Service    string            `json:"service,omitempty"`
	Managed    bool              `json:"managed"`
	Labels     map[string]string `json:"-"`
}

// List returns containers. all includes stopped containers.
func (m *Manager) List(ctx context.Context, all bool) ([]Container, error) {
	if !m.runner.Available("docker") {
		return nil, ErrUnavailable
	}
	args := []string{"ps", "--no-trunc", "--format", "{{json .}}"}
	if all {
		args = append(args, "--all")
	}
	res, err := m.runner.Run(ctx, "docker", args...)
	if err != nil {
		if strings.Contains(strings.ToLower(res.Stderr), "cannot connect") {
			return nil, ErrUnavailable
		}
		return nil, fmt.Errorf("docker ps: %w", err)
	}
	var out []Container
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw struct {
			ID      string `json:"ID"`
			Names   string `json:"Names"`
			Image   string `json:"Image"`
			State   string `json:"State"`
			Status  string `json:"Status"`
			Created string `json:"CreatedAt"`
			Ports   string `json:"Ports"`
			Labels  string `json:"Labels"`
		}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			m.logger.Warn("unparseable docker ps line", "error", err)
			continue
		}
		c := Container{
			ID: raw.ID, Name: raw.Names, Image: raw.Image, State: raw.State,
			Status: raw.Status, CreatedAt: raw.Created, Ports: raw.Ports,
			Labels: parseLabels(raw.Labels),
		}
		c.Project = c.Labels["com.docker.compose.project"]
		c.Service = c.Labels["com.docker.compose.service"]
		c.Managed = c.Labels["io.dinhoos.managed"] == "true"
		out = append(out, c)
	}
	return out, nil
}

func parseLabels(s string) map[string]string {
	out := map[string]string{}
	if s == "" {
		return out
	}
	// Docker joins labels with commas; compose labels may themselves contain
	// commas in rare cases, but key=value pairs are sufficient here.
	for _, kv := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			out[k] = v
		}
	}
	return out
}

// InspectDetail is a sanitized container inspection (no environment values).
type InspectDetail struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Image        string            `json:"image"`
	Created      string            `json:"created"`
	State        InspectState      `json:"state"`
	Restart      string            `json:"restartPolicy"`
	Platform     string            `json:"platform"`
	Mounts       []InspectMount    `json:"mounts"`
	Networks     map[string]any    `json:"networks"`
	PortBindings map[string]any    `json:"portBindings"`
	Labels       map[string]string `json:"labels"`
	Health       *InspectHealth    `json:"health,omitempty"`
}

// InspectState is the container runtime state.
type InspectState struct {
	Status     string `json:"status"`
	Running    bool   `json:"running"`
	Paused     bool   `json:"paused"`
	Restarting bool   `json:"restarting"`
	OOMKilled  bool   `json:"oomKilled"`
	ExitCode   int    `json:"exitCode"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

// InspectMount is a mount entry.
type InspectMount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode"`
	RW          bool   `json:"rw"`
}

// InspectHealth is a healthcheck result.
type InspectHealth struct {
	Status        string `json:"status"`
	FailingStreak int    `json:"failingStreak"`
	Log           []struct {
		Start    string `json:"Start"`
		ExitCode int    `json:"ExitCode"`
		Output   string `json:"Output"`
	} `json:"log"`
}

// Inspect returns sanitized container details.
func (m *Manager) Inspect(ctx context.Context, id string) (InspectDetail, error) {
	if !idRe.MatchString(id) {
		return InspectDetail{}, errors.New("invalid container id")
	}
	res, err := m.runner.Run(ctx, "docker", "inspect", id)
	if err != nil {
		return InspectDetail{}, fmt.Errorf("docker inspect: %w", err)
	}
	var raw []struct {
		ID      string `json:"Id"`
		Name    string `json:"Name"`
		Created string `json:"Created"`
		State   struct {
			Status     string `json:"Status"`
			Running    bool   `json:"Running"`
			Paused     bool   `json:"Paused"`
			Restarting bool   `json:"Restarting"`
			OOMKilled  bool   `json:"OOMKilled"`
			ExitCode   int    `json:"ExitCode"`
			Error      string `json:"Error"`
			StartedAt  string `json:"StartedAt"`
			FinishedAt string `json:"FinishedAt"`
			Health     *struct {
				Status        string `json:"Status"`
				FailingStreak int    `json:"FailingStreak"`
				Log           []struct {
					Start    string `json:"Start"`
					ExitCode int    `json:"ExitCode"`
					Output   string `json:"Output"`
				} `json:"Log"`
			} `json:"Health"`
		} `json:"State"`
		Config struct {
			Image  string            `json:"Image"`
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
		HostConfig struct {
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
			PortBindings map[string]any `json:"PortBindings"`
		} `json:"HostConfig"`
		Mounts []InspectMount `json:"Mounts"`
		NetworkSettings struct {
			Networks map[string]any `json:"Networks"`
			Platform string         `json:"Platform"`
		} `json:"NetworkSettings"`
		Platform string `json:"Platform"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &raw); err != nil {
		return InspectDetail{}, fmt.Errorf("parse docker inspect: %w", err)
	}
	if len(raw) == 0 {
		return InspectDetail{}, errors.New("container not found")
	}
	r := raw[0]
	d := InspectDetail{
		ID: r.ID, Name: strings.TrimPrefix(r.Name, "/"), Image: r.Config.Image,
		Created: r.Created,
		State: InspectState{
			Status: r.State.Status, Running: r.State.Running, Paused: r.State.Paused,
			Restarting: r.State.Restarting, OOMKilled: r.State.OOMKilled,
			ExitCode: r.State.ExitCode, Error: r.State.Error,
			StartedAt: r.State.StartedAt, FinishedAt: r.State.FinishedAt,
		},
		Restart: r.HostConfig.RestartPolicy.Name, Platform: r.Platform,
		Mounts: r.Mounts, Networks: r.NetworkSettings.Networks,
		PortBindings: r.HostConfig.PortBindings, Labels: r.Config.Labels,
	}
	if r.NetworkSettings.Platform != "" {
		d.Platform = r.NetworkSettings.Platform
	}
	if r.State.Health != nil {
		h := &InspectHealth{Status: r.State.Health.Status, FailingStreak: r.State.Health.FailingStreak}
		for _, l := range r.State.Health.Log {
			h.Log = append(h.Log, struct {
				Start    string `json:"Start"`
				ExitCode int    `json:"ExitCode"`
				Output   string `json:"Output"`
			}{Start: l.Start, ExitCode: l.ExitCode, Output: truncate(l.Output, 2000)})
		}
		d.Health = h
	}
	return d, nil
}

// Action performs start, stop, restart or remove. Removal of running or
// DinhoOS-managed containers is rejected.
func (m *Manager) Action(ctx context.Context, id, action string) error {
	if !idRe.MatchString(id) {
		return errors.New("invalid container id")
	}
	switch action {
	case "start", "stop", "restart", "remove":
	default:
		return errors.New("unsupported container action")
	}
	if action == "remove" {
		info, err := m.Inspect(ctx, id)
		if err != nil {
			return err
		}
		if info.State.Running {
			return errors.New("stop the container before removing it")
		}
		if info.Labels["io.dinhoos.managed"] == "true" {
			return errors.New("container is managed by a DinhoOS application; uninstall the application instead")
		}
		res, err := m.runner.Run(ctx, "docker", "rm", id)
		if err != nil {
			return fmt.Errorf("docker rm: %s", strings.TrimSpace(res.Stderr))
		}
		return nil
	}
	res, err := m.runner.Run(ctx, "docker", action, id)
	if err != nil {
		return fmt.Errorf("docker %s: %s", action, strings.TrimSpace(res.Stderr))
	}
	return nil
}

// Logs returns bounded container logs.
func (m *Manager) Logs(ctx context.Context, id string, tail int) (string, error) {
	if !idRe.MatchString(id) {
		return "", errors.New("invalid container id")
	}
	if tail <= 0 || tail > 2000 {
		tail = 200
	}
	res, err := m.runner.Run(ctx, "docker", "logs", "--tail", strconv.Itoa(tail), "--timestamps", id)
	if err != nil {
		return "", fmt.Errorf("docker logs: %s", strings.TrimSpace(res.Stderr))
	}
	combined := res.Stdout
	if res.Stderr != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += res.Stderr
	}
	return truncate(combined, 512*1024), nil
}

// Stats is one container's resource snapshot.
type Stats struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	CPUPerc  float64 `json:"cpuPercent"`
	MemUsage string  `json:"memUsage"`
	MemPerc  float64 `json:"memPercent"`
	NetIO    string  `json:"netIo"`
	BlockIO  string  `json:"blockIo"`
	PIDs     int     `json:"pids"`
}

// Stats returns current resource usage.
func (m *Manager) Stats(ctx context.Context, id string) (Stats, error) {
	if !idRe.MatchString(id) {
		return Stats{}, errors.New("invalid container id")
	}
	res, err := m.runner.Run(ctx, "docker", "stats", "--no-stream", "--format", "{{json .}}", id)
	if err != nil {
		return Stats{}, fmt.Errorf("docker stats: %w", err)
	}
	var raw struct {
		ID       string `json:"ID"`
		Name     string `json:"Name"`
		CPUPerc  string `json:"CPUPerc"`
		MemUsage string `json:"MemUsage"`
		MemPerc  string `json:"MemPerc"`
		NetIO    string `json:"NetIO"`
		BlockIO  string `json:"BlockIO"`
		PIDs     string `json:"PIDs"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(res.Stdout)), &raw); err != nil {
		return Stats{}, fmt.Errorf("parse docker stats: %w", err)
	}
	return Stats{
		ID: raw.ID, Name: raw.Name,
		CPUPerc: parsePercent(raw.CPUPerc), MemUsage: raw.MemUsage,
		MemPerc: parsePercent(raw.MemPerc), NetIO: raw.NetIO,
		BlockIO: raw.BlockIO, PIDs: atoi(raw.PIDs),
	}, nil
}

// Compose runs a docker compose command against an explicit project file.
func (m *Manager) Compose(ctx context.Context, project, composeFile string, args ...string) (string, error) {
	if !idRe.MatchString(project) {
		return "", errors.New("invalid compose project")
	}
	allowed := map[string]bool{"up": true, "down": true, "ps": true, "logs": true, "pull": true, "config": true}
	if len(args) == 0 || !allowed[args[0]] {
		return "", errors.New("unsupported compose subcommand")
	}
	full := append([]string{"compose", "--project-name", project, "--file", composeFile}, args...)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := m.runner.Run(ctx, "docker", full...)
	if err != nil {
		return res.Stdout + "\n" + res.Stderr, fmt.Errorf("docker compose %s: %s", args[0], truncate(strings.TrimSpace(res.Stderr), 1000))
	}
	return truncate(res.Stdout+"\n"+res.Stderr, 512*1024), nil
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}
