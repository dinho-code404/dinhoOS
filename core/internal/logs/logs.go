// Package logs reads the systemd journal and DinhoOS audit logs.
package logs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"regexp"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Entry is a normalized log line.
type Entry struct {
	Time     time.Time      `json:"time"`
	Priority string         `json:"priority"`
	Message  string         `json:"message"`
	Unit     string         `json:"unit,omitempty"`
	Source   string         `json:"source,omitempty"`
	PID      string         `json:"pid,omitempty"`
	Fields   map[string]any `json:"fields,omitempty"`
}

// Service reads logs.
type Service struct {
	runner *platform.ExecRunner
	audit  *security.Audit
	logger *slog.Logger
}

// New creates the log service.
func New(runner *platform.ExecRunner, audit *security.Audit, logger *slog.Logger) *Service {
	return &Service{runner: runner, audit: audit, logger: logger}
}

var priorities = map[string]bool{
	"emerg": true, "alert": true, "crit": true, "err": true,
	"warning": true, "notice": true, "info": true, "debug": true,
}

// Journal returns recent journal entries, optionally filtered by unit and
// minimum priority. It requires the core user to be in systemd-journal.
func (s *Service) Journal(ctx context.Context, unit, priority string, lines int) ([]Entry, error) {
	if !s.runner.Available("journalctl") {
		return nil, errors.New("journalctl is not available")
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	args := []string{"--no-pager", "--output=json", "--lines", strconv.Itoa(lines)}
	if unit != "" {
		if !unitNameRe.MatchString(unit) {
			return nil, errors.New("invalid unit name")
		}
		args = append(args, "--unit", unit)
	}
	if priority != "" {
		if !priorities[priority] {
			return nil, errors.New("invalid priority")
		}
		args = append(args, "--priority", priority)
	}
	res, err := s.runner.Run(ctx, "journalctl", args...)
	if err != nil {
		if strings.Contains(strings.ToLower(res.Stderr), "not seeing messages") ||
			strings.Contains(strings.ToLower(res.Stderr), "permission") {
			return nil, fmt.Errorf("journal access denied; ensure the dinhoos user is in the systemd-journal group")
		}
		return nil, fmt.Errorf("journalctl: %w", err)
	}
	var out []Entry
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		e := Entry{
			Time:     parseJournalTime(raw["__REALTIME_TIMESTAMP"]),
			Priority: priorityName(raw["PRIORITY"]),
			Message:  journalMessage(raw["MESSAGE"]),
			Unit:     str(raw["_SYSTEMD_UNIT"]),
			Source:   str(raw["SYSLOG_IDENTIFIER"]),
			PID:      str(raw["_PID"]),
		}
		out = append(out, e)
	}
	return out, nil
}

var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@:_.-]{1,128}$`)

func parseJournalTime(v any) time.Time {
	s := str(v)
	if s == "" {
		return time.Time{}
	}
	us, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(0, us*1000).UTC()
}

func journalMessage(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		// systemd encodes non-UTF8 messages as byte arrays.
		b := make([]byte, 0, len(t))
		for _, x := range t {
			if f, ok := x.(float64); ok && f >= 0 && f <= 255 {
				b = append(b, byte(f))
			}
		}
		return string(b)
	default:
		return str(v)
	}
}

func priorityName(v any) string {
	n, _ := strconv.Atoi(str(v))
	names := []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	if n >= 0 && n < len(names) {
		return names[n]
	}
	return "unknown"
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case json.Number:
		return t.String()
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", t)
	}
}

// AuditEvents returns dashboard security events.
func (s *Service) AuditEvents(limit int) ([]store.AuditEvent, error) {
	if s.audit == nil {
		return nil, errors.New("audit log unavailable")
	}
	return s.audit.List(limit)
}

// Activity returns a compact recent-activity feed for the dashboard.
func (s *Service) Activity(limit int) ([]store.AuditEvent, error) {
	return s.AuditEvents(limit)
}
