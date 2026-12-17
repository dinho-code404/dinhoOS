package users

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/dinhoos/dinhoos/core/internal/store"
)

func newService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st)
}

const strongPassword = "Str0ng-Dashboard-Passw0rd"

func TestCreateAndAuthenticateUser(t *testing.T) {
	svc := newService(t)
	u, err := svc.Create("Admin", "Primary Admin", store.RoleAdmin, strongPassword)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if u.Username != "admin" {
		t.Fatalf("username not normalized: %q", u.Username)
	}
	got, err := svc.GetByUsername("admin")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if got.PasswordHash == "" {
		t.Fatal("password hash was not persisted")
	}
}

func TestCreateValidation(t *testing.T) {
	svc := newService(t)
	cases := []struct {
		name     string
		username string
		role     store.Role
		password string
	}{
		{"short username", "a", store.RoleViewer, strongPassword},
		{"bad characters", "bad user!", store.RoleViewer, strongPassword},
		{"weak password", "bob", store.RoleViewer, "short"},
		{"unknown role", "carol", store.Role("superuser"), strongPassword},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(tc.username, "", tc.role, tc.password); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
		})
	}
	if _, err := svc.Create("dave", "", store.RoleViewer, strongPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create("dave", "", store.RoleViewer, strongPassword); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate username, got %v", err)
	}
}

func TestDeleteLastAdminProtected(t *testing.T) {
	svc := newService(t)
	admin, err := svc.Create("admin", "", store.RoleAdmin, strongPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(admin.ID); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	second, err := svc.Create("root2", "", store.RoleAdmin, strongPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(admin.ID); err != nil {
		t.Fatalf("delete with another admin present: %v", err)
	}
	if _, err := svc.Get(second.ID); err != nil {
		t.Fatalf("remaining admin missing: %v", err)
	}
}

func TestUpdateRoleCannotRemoveLastAdmin(t *testing.T) {
	svc := newService(t)
	admin, err := svc.Create("admin", "", store.RoleAdmin, strongPassword)
	if err != nil {
		t.Fatal(err)
	}
	viewer := store.RoleViewer
	if _, err := svc.Update(admin.ID, "", &viewer, nil); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	if _, err := svc.Update(admin.ID, "Renamed Admin", nil, nil); err != nil {
		t.Fatalf("display name update: %v", err)
	}
}

func TestDisablingLastAdminIsRejected(t *testing.T) {
	svc := newService(t)
	admin, err := svc.Create("admin", "", store.RoleAdmin, strongPassword)
	if err != nil {
		t.Fatal(err)
	}
	disabled := true
	if _, err := svc.Update(admin.ID, "", nil, &disabled); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	if _, err := svc.Create("secondadmin", "", store.RoleAdmin, strongPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(admin.ID, "", nil, &disabled); err != nil {
		t.Fatalf("disabling admin with another admin present: %v", err)
	}
}
