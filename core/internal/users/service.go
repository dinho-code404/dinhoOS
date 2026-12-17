// Package users manages dashboard accounts.
package users

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Errors returned by the service.
var (
	ErrNotFound   = errors.New("user not found")
	ErrConflict   = errors.New("user already exists")
	ErrLastAdmin  = errors.New("cannot remove the last enabled administrator")
	ErrInvalid    = errors.New("invalid user data")
	ErrDisabled   = errors.New("user is disabled")
)

var usernameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,31}$`)

// Service provides user persistence and password management.
type Service struct {
	store *store.Store
	now   func() time.Time
}

// New returns a user service.
func New(st *store.Store) *Service {
	return &Service{store: st, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock overrides the clock in tests.
func (s *Service) SetClock(fn func() time.Time) { s.now = fn }

// Count returns the number of accounts.
func (s *Service) Count() (int, error) { return s.store.Count(store.BucketUsers) }

// ValidateUsername checks the username rules.
func ValidateUsername(username string) error {
	if !usernameRe.MatchString(username) {
		return fmt.Errorf("%w: username must be 3-32 characters, start with a letter, and contain only lowercase letters, digits, '-' or '_'", ErrInvalid)
	}
	return nil
}

// Create adds a user with a hashed password.
func (s *Service) Create(username, displayName string, role store.Role, password string) (*store.User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if !role.Valid() {
		return nil, fmt.Errorf("%w: unknown role", ErrInvalid)
	}
	if err := security.ValidatePassword(password, username); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	if existing, _ := s.GetByUsername(username); existing != nil {
		return nil, ErrConflict
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}
	now := s.now()
	u := &store.User{
		ID:           security.NewID(8),
		Username:     username,
		DisplayName:  strings.TrimSpace(displayName),
		Role:         role,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if u.DisplayName == "" {
		u.DisplayName = username
	}
	if err := s.store.Put(store.BucketUsers, u.ID, u); err != nil {
		return nil, err
	}
	return u, nil
}

// Get loads a user by ID.
func (s *Service) Get(id string) (*store.User, error) {
	var u store.User
	found, err := s.store.Get(store.BucketUsers, id, &u)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return &u, nil
}

// GetByUsername finds a user by username.
func (s *Service) GetByUsername(username string) (*store.User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	var found *store.User
	err := s.store.ForEach(store.BucketUsers, func(_ string, raw []byte) error {
		var u store.User
		if err := decode(raw, &u); err != nil {
			return err
		}
		if u.Username == username {
			cp := u
			found = &cp
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, ErrNotFound
	}
	return found, nil
}

// List returns all users sorted by creation time.
func (s *Service) List() ([]store.User, error) {
	var out []store.User
	err := s.store.ForEach(store.BucketUsers, func(_ string, raw []byte) error {
		var u store.User
		if err := decode(raw, &u); err != nil {
			return err
		}
		out = append(out, u)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, err
}

// Update changes profile fields. Empty values leave fields unchanged.
func (s *Service) Update(id, displayName string, role *store.Role, disabled *bool) (*store.User, error) {
	u, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if role != nil && !role.Valid() {
		return nil, fmt.Errorf("%w: unknown role", ErrInvalid)
	}
	wasAdmin := u.Role == store.RoleAdmin && !u.Disabled
	willAdmin := wasAdmin
	if role != nil {
		u.Role = *role
		willAdmin = *role == store.RoleAdmin && !u.Disabled
	}
	if disabled != nil {
		u.Disabled = *disabled
		willAdmin = u.Role == store.RoleAdmin && !*disabled
	}
	if wasAdmin && !willAdmin {
		if err := s.ensureAnotherAdmin(id); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(displayName) != "" {
		u.DisplayName = strings.TrimSpace(displayName)
	}
	u.UpdatedAt = s.now()
	if err := s.store.Put(store.BucketUsers, u.ID, u); err != nil {
		return nil, err
	}
	return u, nil
}

// SetPassword replaces a user's password hash.
func (s *Service) SetPassword(id, password string) error {
	u, err := s.Get(id)
	if err != nil {
		return err
	}
	if err := security.ValidatePassword(password, u.Username); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	u.UpdatedAt = s.now()
	return s.store.Put(store.BucketUsers, u.ID, u)
}

// TouchLogin records a successful login.
func (s *Service) TouchLogin(id string) error {
	u, err := s.Get(id)
	if err != nil {
		return err
	}
	now := s.now()
	u.LastLoginAt = &now
	return s.store.Put(store.BucketUsers, u.ID, u)
}

// Delete removes a user, protecting the last administrator.
func (s *Service) Delete(id string) error {
	u, err := s.Get(id)
	if err != nil {
		return err
	}
	if u.Role == store.RoleAdmin {
		if err := s.ensureAnotherAdmin(id); err != nil {
			return err
		}
	}
	return s.store.Delete(store.BucketUsers, id)
}

func decode(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

func (s *Service) ensureAnotherAdmin(excludeID string) error {
	list, err := s.List()
	if err != nil {
		return err
	}
	for _, u := range list {
		if u.ID != excludeID && u.Role == store.RoleAdmin && !u.Disabled {
			return nil
		}
	}
	return ErrLastAdmin
}
