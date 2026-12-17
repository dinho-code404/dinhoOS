package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/security"
)

// JobManager runs long, auditable operations (package upgrades) and persists
// their status so a helper restart does not lose history.
type JobManager struct {
	mu       sync.Mutex
	dir      string
	logDir   string
	runner   *platform.ExecRunner
	logger   *slog.Logger
	jobs     map[string]*privileged.Job
	maxJobs  int
}

// NewJobManager creates a job manager.
func NewJobManager(dir, logDir string, runner *platform.ExecRunner, logger *slog.Logger) *JobManager {
	if logDir == "" {
		logDir = dir
	}
	m := &JobManager{
		dir: dir, logDir: logDir, runner: runner, logger: logger,
		jobs: map[string]*privileged.Job{}, maxJobs: 50,
	}
	m.load()
	return m
}

func (m *JobManager) load() {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "job-") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.dir, e.Name()))
		if err != nil {
			continue
		}
		var j privileged.Job
		if json.Unmarshal(data, &j) != nil {
			continue
		}
		if j.Status == "running" {
			// The process that owned this job is gone.
			j.Status = "failed"
			j.Error = "helper restarted before the job completed"
			j.FinishedAt = time.Now().UTC()
		}
		m.jobs[j.ID] = &j
	}
}

// Start launches a job. Only one job of each kind may run at a time.
func (m *JobManager) Start(kind, actor string, fn func(ctx context.Context, log *os.File) error) (privileged.Job, error) {
	m.mu.Lock()
	for _, j := range m.jobs {
		if j.Kind == kind && j.Status == "running" {
			m.mu.Unlock()
			return privileged.Job{}, &privileged.OpError{Code: "job_in_progress", Message: "an operation of this type is already running"}
		}
	}
	id := security.NewID(6)
	job := privileged.Job{
		ID:        id,
		Kind:      kind,
		Status:    "running",
		StartedAt: time.Now().UTC(),
		Actor:     actor,
		LogPath:   filepath.Join(m.logDir, fmt.Sprintf("%s-%s.log", kind, id)),
	}
	if err := os.MkdirAll(m.logDir, 0o750); err != nil {
		m.mu.Unlock()
		return privileged.Job{}, fmt.Errorf("create job log directory: %w", err)
	}
	f, err := os.OpenFile(job.LogPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		m.mu.Unlock()
		return privileged.Job{}, fmt.Errorf("create job log: %w", err)
	}
	fmt.Fprintf(f, "DinhoOS job %s (%s) started at %s\n\n", job.ID, job.Kind, job.StartedAt.Format(time.RFC3339))
	m.jobs[id] = &job
	m.persistLocked(&job)
	m.mu.Unlock()

	go func() {
		defer f.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		runErr := fn(ctx, f)
		finished := time.Now().UTC()
		m.mu.Lock()
		j := m.jobs[id]
		if j != nil {
			j.FinishedAt = finished
			if runErr != nil {
				j.Status = "failed"
				j.Error = runErr.Error()
				if !errors.Is(runErr, context.Canceled) {
					fmt.Fprintf(f, "\n==> FAILED: %v\n", runErr)
				}
			} else {
				j.Status = "success"
				fmt.Fprintf(f, "\n==> Finished successfully at %s\n", finished.Format(time.RFC3339))
			}
			m.persistLocked(j)
		}
		m.pruneLocked()
		m.mu.Unlock()
		if runErr != nil {
			m.logger.Error("job failed", "id", id, "kind", kind, "error", runErr)
		} else {
			m.logger.Info("job completed", "id", id, "kind", kind)
		}
	}()
	return job, nil
}

// Get returns a job by ID.
func (m *JobManager) Get(id string) (privileged.Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return privileged.Job{}, false
	}
	return *j, true
}

// ListJSON returns jobs newest-first as JSON.
func (m *JobManager) ListJSON() (json.RawMessage, error) {
	m.mu.Lock()
	jobs := make([]privileged.Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, *j)
	}
	m.mu.Unlock()
	sort.Slice(jobs, func(i, k int) bool { return jobs[i].StartedAt.After(jobs[k].StartedAt) })
	if len(jobs) > 20 {
		jobs = jobs[:20]
	}
	return json.Marshal(jobs)
}

func (m *JobManager) persistLocked(j *privileged.Job) {
	data, err := json.Marshal(j)
	if err != nil {
		m.logger.Error("encode job", "error", err)
		return
	}
	path := filepath.Join(m.dir, "job-"+j.ID+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		m.logger.Error("write job status", "error", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		m.logger.Error("rename job status", "error", err)
	}
}

func (m *JobManager) pruneLocked() {
	if len(m.jobs) <= m.maxJobs {
		return
	}
	jobs := make([]*privileged.Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	sort.Slice(jobs, func(i, k int) bool { return jobs[i].StartedAt.Before(jobs[k].StartedAt) })
	for i := 0; i < len(jobs)-m.maxJobs; i++ {
		if jobs[i].Status == "running" {
			continue
		}
		delete(m.jobs, jobs[i].ID)
		_ = os.Remove(filepath.Join(m.dir, "job-"+jobs[i].ID+".json"))
	}
}
