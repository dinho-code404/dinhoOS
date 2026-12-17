// Package platform runs external commands safely.
//
// Rules enforced here:
//   - no shell is ever used; arguments are passed as a slice
//   - binaries are resolved once at startup from a fixed allowlist
//   - every execution has a timeout and bounded output
//   - environment is minimal and explicit
package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout bounds short management commands.
const DefaultTimeout = 30 * time.Second

// MaxOutputBytes bounds captured stdout+stderr.
const MaxOutputBytes = 4 << 20

// Result is the outcome of an executed command.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
	TimedOut bool
}

// Runner abstracts command execution so tests can inject fakes.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (Result, error)
}

// ExecRunner executes real binaries with a minimal environment.
type ExecRunner struct {
	// Binaries maps logical names to absolute paths discovered at startup.
	Binaries map[string]string
	// Env is the extra environment passed to child processes.
	Env []string
	// Timeout overrides DefaultTimeout when non-zero.
	Timeout time.Duration
	mu      sync.Mutex
}

// NewExecRunner resolves an allowlist of binaries and returns a runner.
// Missing binaries are simply absent from the map; callers must check with
// Available before use so the API can report "unavailable" instead of
// fabricating data.
func NewExecRunner(binaries ...string) *ExecRunner {
	r := &ExecRunner{Binaries: map[string]string{}}
	for _, name := range binaries {
		if p, err := exec.LookPath(name); err == nil {
			abs, err := filepath.Abs(p)
			if err == nil {
				r.Binaries[name] = abs
			}
		}
	}
	return r
}

// Register adds or overrides a resolved binary path. Used by tests.
func (r *ExecRunner) Register(name, path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Binaries == nil {
		r.Binaries = map[string]string{}
	}
	r.Binaries[name] = path
}

// Available reports whether a binary was found.
func (r *ExecRunner) Available(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.Binaries[name]
	return ok
}

// Path returns the absolute path of a resolved binary.
func (r *ExecRunner) Path(name string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.Binaries[name]
	return p, ok
}

// Run executes a resolved binary. name is a logical key, never user input.
func (r *ExecRunner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	path, ok := r.Path(name)
	if !ok {
		return Result{}, fmt.Errorf("binary %q is not available", name)
	}
	timeout := r.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	cmd := exec.CommandContext(ctx, path, args...)
	// Fixed, minimal environment. This prevents PATH hijacking and locale
	// dependent output.
	cmd.Env = append([]string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
		"LANG=C",
		"TERM=dumb",
	}, r.Env...)
	var stdout, stderr boundedBuffer
	stdout.max = MaxOutputBytes
	stderr.max = MaxOutputBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := Result{
		Stdout:   strings.TrimRight(stdout.String(), "\n"),
		Stderr:   strings.TrimRight(stderr.String(), "\n"),
		Duration: time.Since(start),
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		res.ExitCode = 0
		return res, nil
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		if ctx.Err() == context.DeadlineExceeded {
			res.TimedOut = true
			return res, fmt.Errorf("%s timed out after %s", name, timeout)
		}
		return res, &CommandError{Name: name, ExitCode: res.ExitCode, Stderr: res.Stderr}
	case ctx.Err() == context.DeadlineExceeded:
		res.TimedOut = true
		return res, fmt.Errorf("%s timed out after %s", name, timeout)
	default:
		return res, fmt.Errorf("run %s: %w", name, err)
	}
}

// CommandError is a non-zero exit from a child process.
type CommandError struct {
	Name     string
	ExitCode int
	Stderr   string
}

func (e *CommandError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = "no stderr"
	}
	if len(msg) > 512 {
		msg = msg[:512] + "..."
	}
	return fmt.Sprintf("%s exited with code %d: %s", e.Name, e.ExitCode, msg)
}

// Stream runs a command and streams combined output to w. Used for long jobs
// such as package upgrades. The caller controls the timeout via ctx.
func (r *ExecRunner) Stream(ctx context.Context, w io.Writer, name string, args ...string) (Result, error) {
	path, ok := r.Path(name)
	if !ok {
		return Result{}, fmt.Errorf("binary %q is not available", name)
	}
	start := time.Now()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C", "LANG=C", "DEBIAN_FRONTEND=noninteractive",
	}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	res := Result{Duration: time.Since(start)}
	if err == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, &CommandError{Name: name, ExitCode: res.ExitCode}
	}
	return res, fmt.Errorf("run %s: %w", name, err)
}

// boundedBuffer keeps at most max bytes and reports truncation.
type boundedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.max - b.buf.Len()
	if remaining <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		b.buf.Write(p[:remaining])
		b.truncated = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) String() string { return b.buf.String() }

// RequireAbsPath verifies a path is absolute and free of traversal segments.
func RequireAbsPath(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("path must be absolute: %q", p)
	}
	clean := filepath.Clean(p)
	if clean != p {
		return fmt.Errorf("path must be clean: %q", p)
	}
	return nil
}

// Exists reports whether path exists.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
