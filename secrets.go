package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Secrets holds every key and login. It never leaves the server side: screens only
// learn whether something is connected.
type Secrets struct {
	mu   sync.Mutex
	path string
	lost bool
	V    struct {
		Google GoogleAuth           `json:"google"`
		AI     map[string]*AIKey    `json:"ai"`
		Use    string               `json:"use"` // the AI in use
		Bing   string               `json:"bing"`
		Speed  string               `json:"speed"`
		Sites  map[string]*SiteConn `json:"sites"`
	}
}
type AIKey struct {
	Key   string `json:"key"`
	Model string `json:"model"`
}

// SiteConn says which property belongs to a site, and holds its WordPress login.
type SiteConn struct {
	GSC    string `json:"gsc,omitempty"`
	GA     string `json:"ga,omitempty"`
	GAName string `json:"gaName,omitempty"`
	Bing   string `json:"bing,omitempty"`
	WPURL  string `json:"wpUrl,omitempty"`
	WPUser string `json:"wpUser,omitempty"`
	WPPass string `json:"wpPass,omitempty"`
}

func openSecrets(dir string) *Secrets {
	s := &Secrets{path: filepath.Join(dir, "keys.dat")}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if b, err = unseal(b); err == nil {
			err = json.Unmarshal(b, &s.V)
		}
		if err != nil {
			log.Print("keys could not be read: ", err)
			os.Rename(s.path, s.path+".old")
			s.lost = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Print("keys could not be opened: ", err)
	}
	if s.V.AI == nil {
		s.V.AI = map[string]*AIKey{}
	}
	if s.V.Sites == nil {
		s.V.Sites = map[string]*SiteConn{}
	}
	return s
}

// edit changes the keys and saves them, locked.
func (s *Secrets) edit(f func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
	b, err := json.Marshal(s.V)
	if err != nil {
		return err
	}
	if b, err = seal(b); err != nil {
		return fmt.Errorf("the key could not be locked by Windows: %w", err)
	}
	return writeFile(s.path, b)
}
func (s *Secrets) site(id string) SiteConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.V.Sites[id]; c != nil {
		return *c
	}
	return SiteConn{}
}
func (s *Secrets) editSite(id string, f func(*SiteConn)) error {
	return s.edit(func() {
		if s.V.Sites[id] == nil {
			s.V.Sites[id] = &SiteConn{}
		}
		f(s.V.Sites[id])
	})
}
