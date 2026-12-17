// Package system exposes host information, service control and updates.
package system

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/monitoring"
	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Info describes the running DinhoOS instance.
type Info struct {
	Product       string    `json:"product"`
	Version       string    `json:"version"`
	Edition       string    `json:"edition"`
	OS            string    `json:"os"`
	OSID          string    `json:"osId"`
	Kernel        string    `json:"kernel"`
	Architecture  string    `json:"architecture"`
	Hostname      string    `json:"hostname"`
	CPUModel      string    `json:"cpuModel"`
	CPUCores      int       `json:"cpuCores"`
	MemoryTotal   uint64    `json:"memoryTotalBytes"`
	UptimeSeconds float64   `json:"uptimeSeconds"`
	BootTime      time.Time `json:"bootTime"`
	Timezone      string    `json:"timezone"`
	RebootNeeded  bool      `json:"rebootRequired"`
	DockerVersion string    `json:"dockerVersion,omitempty"`
	HelperOK      bool      `json:"helperAvailable"`
	StartedAt     time.Time `json:"coreStartedAt"`
}

// HealthCheck is one diagnostic result.
type HealthCheck struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"` // ok | info | warn | error | unknown
	Detail string `json:"detail,omitempty"`
}

// Service coordinates system operations.
type Service struct {
	runner   *platform.ExecRunner
	client   *privileged.Client
	dockerOK func(context.Context) (string, bool)
	store    *store.Store
	logger   *slog.Logger
	version  string
	now      func() time.Time
	started  time.Time
}

// New creates the system service.
func New(runner *platform.ExecRunner, client *privileged.Client, st *store.Store, logger *slog.Logger, version string, dockerVersion func(context.Context) (string, bool)) *Service {
	return &Service{
		runner: runner, client: client, store: st, logger: logger,
		version: version, dockerOK: dockerVersion,
		now:     func() time.Time { return time.Now().UTC() },
		started: time.Now().UTC(),
	}
}

// Info returns static and semi-static host information.
func (s *Service) Info(ctx context.Context) Info {
	osr := platform.OSRelease()
	hostname := platform.ReadHostname()
	model, cores := platform.CPUModel()
	mem, _ := platform.ReadMemory()
	uptime, _ := platform.ReadUptime()
	info := Info{
		Product: "DinhoOS", Version: s.version, Edition: "Home Server",
		OS: osr["PRETTY_NAME"], OSID: osr["ID"], Kernel: platform.KernelVersion(),
		Architecture: platform.Architecture(), Hostname: hostname,
		CPUModel: model, CPUCores: cores, MemoryTotal: mem.Total,
		UptimeSeconds: platform.Round1(uptime.Seconds()),
		BootTime:      s.now().Add(-uptime).Truncate(time.Second),
		Timezone:      readTimezone(),
		RebootNeeded:  RebootRequired(),
		StartedAt:     s.started,
	}
	if s.client != nil {
		helperCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		info.HelperOK = s.client.Available(helperCtx)
		cancel()
	}
	if s.dockerOK != nil {
		info.DockerVersion, _ = s.dockerOK(ctx)
	}
	return info
}

// RebootRequired reports whether the running kernel differs from the newest
// installed kernel module tree.
func RebootRequired() bool {
	running := platform.KernelVersion()
	entries, err := os.ReadDir("/usr/lib/modules")
	if err != nil || len(entries) == 0 {
		return false
	}
	newest := ""
	for _, e := range entries {
		if e.IsDir() && e.Name() > newest {
			newest = e.Name()
		}
	}
	return newest != "" && newest != running
}

func readTimezone() string {
	if link, err := os.Readlink("/etc/localtime"); err == nil {
		const marker = "zoneinfo/"
		if i := strings.Index(link, marker); i >= 0 {
			return link[i+len(marker):]
		}
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

// Services lists systemd services.
func (s *Service) Services(ctx context.Context) ([]privileged.ServiceInfo, error) {
	var units []privileged.ServiceInfo
	if s.client != nil {
		if err := s.client.Call(ctx, privileged.OpServiceList, nil, &units); err == nil {
			return units, nil
		}
	}
	// Direct read-only fallback (no helper required).
	if !s.runner.Available("systemctl") {
		return nil, errors.New("systemd is not available")
	}
	res, err := s.runner.Run(ctx, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "--no-pager", "--plain")
	if err != nil && res.Stdout == "" {
		return nil, err
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 4 {
			continue
		}
		units = append(units, privileged.ServiceInfo{
			Name: strings.TrimSuffix(f[0], ".service"), Load: f[1], Active: f[2], Sub: f[3],
			Description: strings.Join(f[4:], " "),
		})
	}
	return units, nil
}

// Service returns one unit.
func (s *Service) Service(ctx context.Context, name string) (privileged.ServiceInfo, error) {
	var info privileged.ServiceInfo
	err := s.client.Call(ctx, privileged.OpServiceStatus, map[string]string{"name": name}, &info)
	return info, err
}

// Action controls an allowlisted unit through the helper.
func (s *Service) Action(ctx context.Context, name, action string) error {
	if s.client == nil {
		return privileged.ErrUnavailable
	}
	return s.client.ServiceAction(ctx, name, action)
}

// Power schedules reboot or shutdown.
func (s *Service) Power(ctx context.Context, action string, delay int) error {
	if s.client == nil {
		return privileged.ErrUnavailable
	}
	return s.client.Power(ctx, action, delay)
}

// Updates returns available upgrades and local update history.
func (s *Service) Updates(ctx context.Context) (privileged.UpdateInfo, []store.UpdateRecord, error) {
	if s.client == nil {
		return privileged.UpdateInfo{}, nil, privileged.ErrUnavailable
	}
	info, err := s.client.UpdateCheck(ctx)
	if err != nil && errors.Is(err, privileged.ErrUnavailable) {
		return info, nil, err
	}
	var history []store.UpdateRecord
	_ = s.store.ForEach(store.BucketUpdates, func(k string, raw []byte) error {
		var rec store.UpdateRecord
		if jsonUnmarshal(raw, &rec) == nil {
			history = append(history, rec)
		}
		return nil
	})
	sort.Slice(history, func(i, j int) bool { return history[i].StartedAt.After(history[j].StartedAt) })
	if len(history) > 20 {
		history = history[:20]
	}
	return info, history, nil
}

// ApplyUpdate starts the OS upgrade job and records it.
func (s *Service) ApplyUpdate(ctx context.Context, actor string) (privileged.Job, error) {
	job, err := s.client.UpdateApply(ctx, actor)
	if err != nil {
		return job, err
	}
	rec := store.UpdateRecord{
		ID: job.ID, StartedAt: job.StartedAt, Status: "running",
		LogPath: job.LogPath, Actor: actor,
	}
	if err := s.store.Put(store.BucketUpdates, "upd-"+job.ID, rec); err != nil {
		s.logger.Warn("failed to record update start", "error", err)
	}
	return job, nil
}

// SyncUpdateJob copies terminal job state into update history.
func (s *Service) SyncUpdateJob(ctx context.Context, job privileged.Job) {
	if job.Status == "running" {
		return
	}
	key := "upd-" + job.ID
	var rec store.UpdateRecord
	found, err := s.store.Get(store.BucketUpdates, key, &rec)
	if err != nil {
		return
	}
	if !found {
		rec = store.UpdateRecord{ID: job.ID, StartedAt: job.StartedAt, Actor: job.Actor}
	}
	rec.Status = job.Status
	rec.FinishedAt = job.FinishedAt
	rec.LogPath = job.LogPath
	rec.Error = job.Error
	if err := s.store.Put(store.BucketUpdates, key, rec); err != nil {
		s.logger.Warn("failed to update record", "error", err)
	}
}

// Health evaluates live diagnostics.
func (s *Service) Health(ctx context.Context, snap monitoring.Snapshot) []HealthCheck {
	var checks []HealthCheck
	add := func(id, label, status, detail string) {
		checks = append(checks, HealthCheck{ID: id, Label: label, Status: status, Detail: detail})
	}
	if s.client != nil {
		hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ok := s.client.Available(hctx)
		cancel()
		if ok {
			add("helper", "Privileged helper", "ok", "restricted operations available")
		} else {
			add("helper", "Privileged helper", "warn", "helper is not reachable; privileged actions are unavailable")
		}
	}
	if s.dockerOK != nil {
		if v, ok := s.dockerOK(ctx); ok {
			add("docker", "Docker Engine", "ok", v)
		} else {
			add("docker", "Docker Engine", "warn", "Docker is not available")
		}
	}
	if snap.Memory.Total > 0 {
		if snap.Memory.UsedPercent >= 95 {
			add("memory", "Memory pressure", "error", fmt.Sprintf("%.0f%% used", snap.Memory.UsedPercent))
		} else if snap.Memory.UsedPercent >= 90 {
			add("memory", "Memory pressure", "warn", fmt.Sprintf("%.0f%% used", snap.Memory.UsedPercent))
		} else {
			add("memory", "Memory", "ok", fmt.Sprintf("%.0f%% used", snap.Memory.UsedPercent))
		}
	}
	for _, d := range snap.Disk {
		status := "ok"
		if d.UsedPercent >= 95 {
			status = "error"
		} else if d.UsedPercent >= 90 {
			status = "warn"
		}
		add("disk:"+d.Path, "Disk "+d.Path, status, fmt.Sprintf("%.0f%% used, %.1f GB free", d.UsedPercent, float64(d.FreeBytes)/(1<<30)))
	}
	if len(snap.Temperatures) > 0 {
		max := snap.Temperatures[0]
		for _, t := range snap.Temperatures {
			if t.Celsius > max.Celsius {
				max = t
			}
		}
		status := "ok"
		if max.Celsius >= 90 {
			status = "error"
		} else if max.Celsius >= 80 {
			status = "warn"
		}
		add("temperature", "Temperature", status, fmt.Sprintf("%.1f °C (%s)", max.Celsius, max.Label))
	}
	if snap.CPU.Cores > 0 && snap.CPU.LoadOne > 0 {
		ratio := snap.CPU.LoadOne / float64(snap.CPU.Cores)
		status := "ok"
		if ratio >= 3 {
			status = "error"
		} else if ratio >= 1.5 {
			status = "warn"
		}
		add("load", "Load average", status, fmt.Sprintf("%.2f over %d cores", snap.CPU.LoadOne, snap.CPU.Cores))
	}
	if RebootRequired() {
		add("reboot", "Reboot required", "info", "a newer kernel is installed; reboot to activate it")
	}
	return checks
}

// jsonUnmarshal is a small local helper to avoid importing encoding/json in
// multiple files with the same alias name.
func jsonUnmarshal(raw []byte, dst any) error { return jsonUnmarshalImpl(raw, dst) }

// RebootRequiredDetail is used by the dashboard to explain the state.
func RebootRequiredDetail() string {
	kernel := platform.KernelVersion()
	return fmt.Sprintf("running kernel %s", kernel)
}

// UnitIsActive is a convenience for health checks.
func (s *Service) UnitIsActive(ctx context.Context, unit string) bool {
	if !s.runner.Available("systemctl") {
		return false
	}
	res, err := s.runner.Run(ctx, "systemctl", "is-active", unit)
	return err == nil && strings.TrimSpace(res.Stdout) == "active"
}

// ReadLogFile returns a bounded tail of a file owned by DinhoOS.
func ReadLogFile(path string, maxLines int) ([]string, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || strings.Contains(clean, "..") {
		return nil, errors.New("invalid log path")
	}
	f, err := os.Open(clean)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > maxLines && maxLines > 0 {
			lines = lines[1:]
		}
	}
	return lines, sc.Err()
}
