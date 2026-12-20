package main

import (
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

type Site struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Name      string    `json:"name"`
	Added     time.Time `json:"added"`
	Audits    []Summary `json:"audits"` // newest first
	Workspace string    `json:"workspace"`
	Weekly    bool      `json:"weekly,omitempty"`
}
type Store struct {
	mu         sync.Mutex
	dir        string
	docs       map[string]*Doc
	Sites      []*Site      `json:"sites"`
	Workspaces []*Workspace `json:"workspaces"`
}

func dataDir() (string, error) {
	d := os.Getenv("SEODESK_DATA")
	if d == "" {
		b, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		d = filepath.Join(b, "MetaTag SEO Desk")
	}
	return d, errors.Join(os.MkdirAll(filepath.Join(d, "audits"), 0o700), os.MkdirAll(filepath.Join(d, "docs"), 0o700))
}

func openStore(dir string) (*Store, error) {
	s := &Store{dir: dir, docs: map[string]*Doc{}}
	defer s.defaults()
	b, err := os.ReadFile(filepath.Join(dir, "sites.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(b, s)
}

// defaults puts sites saved by older versions into the first workspace.
func (s *Store) defaults() {
	if len(s.Workspaces) == 0 {
		s.Workspaces = []*Workspace{{ID: mainWorkspace, Name: "My sites"}}
	}
	for _, x := range s.Sites {
		ok := false
		for _, w := range s.Workspaces {
			ok = ok || w.ID == x.Workspace
		}
		if !ok {
			x.Workspace = s.Workspaces[0].ID
		}
	}
}
func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func writeFile(p string, b []byte) error {
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}
func (s *Store) save() error {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, "sites.json"), b)
}
func (s *Store) find(id string) *Site {
	for _, x := range s.Sites {
		if x.ID == id {
			return x
		}
	}
	return nil
}
func (s *Store) add(u, ws string) (*Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.Sites {
		if x.Name == bareHost(u) {
			return nil, errors.New("that site is already added")
		}
	}
	x := &Site{ID: newID(), URL: u, Name: bareHost(u), Added: time.Now(), Workspace: ws, Audits: []Summary{}}
	s.Sites = append(s.Sites, x)
	s.defaults()
	return x, s.save()
}
func (s *Store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.Sites {
		if x.ID == id {
			for _, a := range x.Audits {
				os.Remove(s.path(id, a.ID))
			}
			os.Remove(s.docPath(id))
			delete(s.docs, id)
			s.Sites = append(s.Sites[:i], s.Sites[i+1:]...)
			return s.save()
		}
	}
	return errors.New("site not found")
}
func (s *Store) path(site, id string) string {
	return filepath.Join(s.dir, "audits", site+"-"+id+".json.gz")
}
func (s *Store) saveAudit(id string, a *Audit) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.find(id)
	if x == nil {
		return errors.New("the site was removed while the audit ran")
	}
	p := s.path(id, a.ID)
	f, err := os.Create(p + ".tmp")
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	e1, e2, e3 := json.NewEncoder(z).Encode(a), z.Close(), f.Close()
	if err := errors.Join(e1, e2, e3); err != nil {
		return err
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		return err
	}
	x.Audits = append([]Summary{a.Summary}, x.Audits...)
	for len(x.Audits) > 30 {
		os.Remove(s.path(id, x.Audits[len(x.Audits)-1].ID))
		x.Audits = x.Audits[:len(x.Audits)-1]
	}
	return s.save()
}

var safeID = regexp.MustCompile(`^[0-9a-f-]{6,40}$`)

func (s *Store) loadAudit(site, id string) (*Audit, error) {
	if !safeID.MatchString(site) || !safeID.MatchString(id) {
		return nil, errors.New("audit not found")
	}
	f, err := os.Open(s.path(site, id))
	if err != nil {
		return nil, errors.New("audit not found")
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	a := &Audit{}
	return a, json.NewDecoder(z).Decode(a)
}
