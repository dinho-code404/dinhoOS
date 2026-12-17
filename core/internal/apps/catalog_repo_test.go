package apps

import (
	"fmt"
	"path/filepath"
	"testing"
)

// TestRepositoryCatalog validates the shipped application catalog. It runs
// against the real YAML files, so a broken manifest fails CI.
func TestRepositoryCatalog(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "app-store")
	c, err := LoadCatalog(dir)
	if err != nil {
		t.Fatalf("LoadCatalog(%s): %v", dir, err)
	}
	if errs := c.LoadErrors(); len(errs) > 0 {
		for _, e := range errs {
			t.Errorf("catalog error: %v", e)
		}
	}
	want := []string{
		"nextcloud", "immich", "jellyfin", "plex", "pihole", "portainer",
		"home-assistant", "postgresql", "mariadb", "redis", "vaultwarden",
		"syncthing", "gitea", "uptime-kuma",
	}
	got := map[string]*Manifest{}
	for _, m := range c.List() {
		got[m.ID] = m
	}
	if len(got) != len(want) {
		t.Fatalf("catalog has %d applications, want %d", len(got), len(want))
	}
	ports := map[string]string{}
	for _, id := range want {
		m, ok := got[id]
		if !ok {
			t.Errorf("missing application %q", id)
			continue
		}
		if m.Notes == "" {
			t.Errorf("%s: notes are required for maintainers", id)
		}
		for _, svc := range m.Services {
			for _, p := range svc.Ports {
				proto := p.Protocol
				if proto == "" {
					proto = "tcp"
				}
				key := fmt.Sprintf("%d/%s", p.Host, proto)
				if other, dup := ports[key]; dup {
					t.Errorf("host port %s is used by both %s and %s", key, other, id)
				}
				ports[key] = id
			}
		}
	}
	if t.Failed() {
		t.Logf("loaded %d manifests, %d load errors", len(got), len(c.LoadErrors()))
	}
}
