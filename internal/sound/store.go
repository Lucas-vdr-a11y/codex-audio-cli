package sound

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

const maxStoredGenerations = 500

// Store persists the generation records this CLI created so `sound get` can
// report the full SoundGeneration the service itself does not echo back.
type Store struct {
	Path string
}

// NewStore returns the local generation store under home.
func NewStore(home string) *Store {
	return &Store{Path: filepath.Join(home, "generations.json")}
}

type storeFile struct {
	Generations map[string]*Generation `json:"generations"`
}

// Remember records the metadata of one generation (without its files or error).
func (s *Store) Remember(g *Generation) error {
	if s == nil || g == nil || g.ID == "" {
		return nil
	}
	sf, err := s.read()
	if err != nil {
		return err
	}
	meta := *g
	meta.Files = nil
	meta.Error = nil
	if meta.CreatedAt == "" {
		meta.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	sf.Generations[g.ID] = &meta
	pruneStore(sf)
	return s.write(sf)
}

// Load returns the locally recorded generation for id, when this CLI made it.
func (s *Store) Load(id string) (*Generation, bool) {
	if s == nil || id == "" {
		return nil, false
	}
	sf, err := s.read()
	if err != nil {
		return nil, false
	}
	g, ok := sf.Generations[id]
	return g, ok && g != nil
}

// LookupGeneration reads the record for id from the store under home.
func LookupGeneration(home, id string) (*Generation, bool) {
	return NewStore(home).Load(id)
}

func pruneStore(sf *storeFile) {
	if len(sf.Generations) <= maxStoredGenerations {
		return
	}
	type entry struct{ id, created string }
	entries := make([]entry, 0, len(sf.Generations))
	for id, g := range sf.Generations {
		created := ""
		if g != nil {
			created = g.CreatedAt
		}
		entries = append(entries, entry{id, created})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].created == entries[j].created {
			return entries[i].id < entries[j].id
		}
		return entries[i].created < entries[j].created
	})
	for _, e := range entries[:len(entries)-maxStoredGenerations] {
		delete(sf.Generations, e.id)
	}
}

func (s *Store) read() (*storeFile, error) {
	if s.Path == "" {
		return nil, errs.New(errs.Internal, "the generation store has no path")
	}
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return &storeFile{Generations: map[string]*Generation{}}, nil
		}
		return nil, errs.Wrap(errs.Internal, fmt.Sprintf("cannot read %s", s.Path), err)
	}
	sf := &storeFile{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, sf); err != nil {
			return nil, errs.Wrap(errs.Internal, fmt.Sprintf("%s is not valid JSON", s.Path), err)
		}
	}
	if sf.Generations == nil {
		sf.Generations = map[string]*Generation{}
	}
	return sf, nil
}

func (s *Store) write(sf *storeFile) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errs.Wrap(errs.Internal, "cannot create the configuration directory", err)
	}
	body, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return errs.Wrap(errs.Internal, "cannot encode the generation store", err)
	}
	tmp, err := os.CreateTemp(dir, "generations-*.tmp")
	if err != nil {
		return errs.Wrap(errs.Internal, "cannot write the generation store", err)
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil && !os.IsPermission(err) {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot set generation store permissions", err)
	}
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot write the generation store", err)
	}
	_ = tmp.Close()
	if err := os.Rename(tmpName, s.Path); err != nil {
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot replace the generation store", err)
	}
	return nil
}

// mergeLocal fills the fields the service record omits from the locally
// remembered generation. Service-reported values always win.
func mergeLocal(g, local *Generation) {
	if g == nil || local == nil {
		return
	}
	if g.Type == "" {
		g.Type = local.Type
	}
	if g.Prompt == "" {
		g.Prompt = local.Prompt
	}
	if g.ParentID == "" {
		g.ParentID = local.ParentID
	}
	if g.Voice == "" {
		g.Voice = local.Voice
	}
	if g.Instrumental == nil {
		g.Instrumental = local.Instrumental
	}
	if g.Language == "" {
		g.Language = local.Language
	}
	if g.Seed == nil {
		g.Seed = local.Seed
	}
	if g.CreatedAt == "" {
		g.CreatedAt = local.CreatedAt
	}
	if g.CompletedAt == "" && g.Status == "succeeded" {
		g.CompletedAt = local.CompletedAt
	}
	if len(g.Params) == 0 {
		g.Params = local.Params
	}
}
