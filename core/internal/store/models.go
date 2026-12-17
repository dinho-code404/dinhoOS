package store

import "time"

// Role is a dashboard authorization role.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// ValidRole reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleOperator, RoleViewer:
		return true
	}
	return false
}

// AtLeast reports whether r has at least the permissions of min.
// admin > operator > viewer.
func (r Role) AtLeast(min Role) bool {
	rank := map[Role]int{RoleViewer: 1, RoleOperator: 2, RoleAdmin: 3}
	return rank[r] >= rank[min] && rank[r] != 0
}

// User is a dashboard account (not a Linux account).
type User struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"displayName"`
	Role         Role       `json:"role"`
	PasswordHash string     `json:"passwordHash,omitempty"`
	Disabled     bool       `json:"disabled"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	LastLoginAt  *time.Time `json:"lastLoginAt,omitempty"`
}

// Public returns a copy safe to serialize to API clients: the password hash is
// removed. Every API response containing a user must use this copy.
func (u User) Public() User {
	u.PasswordHash = ""
	return u
}

// Session is a server-side session record. Only the token hash is stored.
type Session struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	TokenHash string    `json:"-"`
	// CSRF is persisted so authenticated pages can reuse the token. It is
	// never serialized to API clients except through the dedicated endpoint.
	CSRF      string    `json:"csrf"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	LastSeen  time.Time `json:"lastSeen"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"userAgent"`
}

// AuditEvent is an append-only security/audit record.
type AuditEvent struct {
	ID        string         `json:"id"`
	Time      time.Time      `json:"time"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	Target    string         `json:"target,omitempty"`
	Result    string         `json:"result"` // success | failure
	IP        string         `json:"ip,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

// Settings holds instance-wide configuration editable from the dashboard.
// Only settings with real, implemented behavior are stored.
type Settings struct {
	LoginBanner string    `json:"loginBanner"`
	BackupKeep  int       `json:"backupKeep"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UpdatedBy   string    `json:"updatedBy"`
}

// DefaultSettings returns safe defaults.
func DefaultSettings() Settings {
	return Settings{LoginBanner: "", BackupKeep: 10}
}

// AppInstall records an installed application.
type AppInstall struct {
	ID           string            `json:"id"`
	ManifestHash string            `json:"manifestHash"`
	InstalledAt  time.Time         `json:"installedAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
	Version      string            `json:"version"`
	Status       string            `json:"status"` // installed | running | stopped | error
	DataDir      string            `json:"dataDir"`
	Project      string            `json:"project"`
	Env          map[string]string `json:"-"` // secrets stay in the app directory
	AutoStart    bool              `json:"autoStart"`
	LastError    string            `json:"lastError,omitempty"`
}

// BackupRecord describes a completed or failed backup.
type BackupRecord struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"createdAt"`
	FinishedAt time.Time `json:"finishedAt"`
	Status     string    `json:"status"` // running | success | failed
	Sources    []string  `json:"sources"`
	Path       string    `json:"path"`
	SizeBytes  int64     `json:"sizeBytes"`
	SHA256     string    `json:"sha256"`
	Kind       string    `json:"kind"` // manual | scheduled
	Error      string    `json:"error,omitempty"`
	Verified   bool      `json:"verified"`
	RestoredAt *time.Time `json:"restoredAt,omitempty"`
}

// BackupSchedule is a recurring backup configuration.
type BackupSchedule struct {
	ID        string    `json:"id"`
	Cron      string    `json:"cron"` // @daily, @hourly, or 5-field cron
	Sources   []string  `json:"sources"`
	Enabled   bool      `json:"enabled"`
	Keep      int       `json:"keep"`
	CreatedAt time.Time `json:"createdAt"`
	LastRun   *time.Time `json:"lastRun,omitempty"`
	NextRun   *time.Time `json:"nextRun,omitempty"`
	LastError string    `json:"lastError,omitempty"`
}

// UpdateRecord is one OS update attempt.
type UpdateRecord struct {
	ID         string    `json:"id"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	Status     string    `json:"status"` // running | success | failed
	Packages   []string  `json:"packages,omitempty"`
	LogPath    string    `json:"logPath,omitempty"`
	Error      string    `json:"error,omitempty"`
	Actor      string    `json:"actor"`
}

// Event is a lightweight activity feed item (also mirrored to audit).
type Event struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	Actor  string    `json:"actor,omitempty"`
}
