package apps

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Catalog is a validated set of application manifests.
type Catalog struct {
	dir       string
	manifests map[string]*Manifest
	hashes    map[string]string
	loadErrs  []error
}

// LoadCatalog reads every *.yaml file in dir. Invalid manifests are skipped
// and reported in LoadErrors so one bad file cannot disable the whole store.
func LoadCatalog(dir string) (*Catalog, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read catalog directory: %w", err)
	}
	c := &Catalog{dir: dir, manifests: map[string]*Manifest{}, hashes: map[string]string{}}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			c.loadErrs = append(c.loadErrs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		dec := yaml.NewDecoder(strings.NewReader(string(raw)))
		dec.KnownFields(true)
		var m Manifest
		if err := dec.Decode(&m); err != nil {
			c.loadErrs = append(c.loadErrs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		// Reject multi-document files.
		var extra any
		if err := dec.Decode(&extra); err == nil {
			c.loadErrs = append(c.loadErrs, fmt.Errorf("%s: multiple YAML documents are not allowed", e.Name()))
			continue
		}
		if err := m.Validate(); err != nil {
			c.loadErrs = append(c.loadErrs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if _, dup := c.manifests[m.ID]; dup {
			c.loadErrs = append(c.loadErrs, fmt.Errorf("%s: duplicate application id %q", e.Name(), m.ID))
			continue
		}
		cp := m
		c.manifests[m.ID] = &cp
		sum := sha256.Sum256(raw)
		c.hashes[m.ID] = hex.EncodeToString(sum[:])
	}
	if len(c.manifests) == 0 {
		return c, errors.New("application catalog is empty or every manifest is invalid")
	}
	return c, nil
}

// LoadErrors returns non-fatal manifest problems.
func (c *Catalog) LoadErrors() []error { return c.loadErrs }

// List returns manifests sorted by name.
func (c *Catalog) List() []*Manifest {
	out := make([]*Manifest, 0, len(c.manifests))
	for _, m := range c.manifests {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns one manifest.
func (c *Catalog) Get(id string) (*Manifest, bool) {
	m, ok := c.manifests[id]
	return m, ok
}

// Hash returns the manifest file hash for change detection.
func (c *Catalog) Hash(id string) string { return c.hashes[id] }

// Dir returns the catalog directory.
func (c *Catalog) Dir() string { return c.dir }
