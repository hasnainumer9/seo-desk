package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDocs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SEODESK_DATA", dir)
	dataDir()
	// Data saved by version 0.2: no workspaces, no docs.
	os.WriteFile(filepath.Join(dir, "sites.json"), []byte(`{"sites":[{"id":"aabbccddeeff","url":"https://a.com/","name":"a.com","audits":null}]}`), 0o600)
	s, err := openStore(dir)
	if err != nil || s.Sites[0].Workspace != mainWorkspace {
		t.Fatal("old data", err, s.Sites[0])
	}
	id := s.Sites[0].ID
	zero := 0
	rev, err := s.change(id, []Op{{Op: "add", Tab: "tasks", Row: Row{"id": "r1", "page": "One"}}, {Op: "add", Tab: "tasks", Row: Row{"id": "r2"}, At: &zero}, {Op: "data", Key: "meta", Value: json.RawMessage(`{"a":1}`)}})
	if err != nil || rev != 1 {
		t.Fatal(rev, err)
	}
	// One bad change cancels the whole batch.
	if _, err = s.change(id, []Op{{Op: "set", Tab: "tasks", ID: "r1", Vals: Row{"page": "X"}}, {Op: "del", Tab: "tasks", ID: "nope"}}); err == nil {
		t.Fatal("bad batch accepted")
	}
	s, _ = openStore(dir) // as after a restart
	d, err := s.doc(id)
	if err != nil || len(d.Tabs["tasks"]) != 2 || d.Tabs["tasks"][0]["id"] != "r2" || d.Tabs["tasks"][1]["page"] != "One" {
		t.Fatal(d, err)
	}
	s.change(id, []Op{{Op: "add", Tab: "ailog", Row: Row{"id": "l1"}}})
	for _, o := range []Op{{Op: "del", Tab: "ailog", ID: "l1"}, {Op: "add", Tab: "tasks", Row: Row{"id": "r1"}}, {Op: "add", Tab: "../x", Row: Row{"id": "q"}}} {
		if _, err := s.change(id, []Op{o}); err == nil {
			t.Error("accepted ", o)
		}
	}
	if _, err := s.doc("../../etc/passwd"); err == nil {
		t.Error("unknown id accepted")
	}
	if err := s.remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.docPath(id)); err == nil {
		t.Error("the plan of a removed site is still on disk")
	}
}

func TestSpeedAndWeekly(t *testing.T) {
	calls := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("key") != "K" || r.URL.Query().Get("strategy") != "mobile" {
			t.Error(r.URL)
		}
		if calls == 2 {
			w.WriteHeader(429)
			return
		}
		w.Write([]byte(`{"lighthouseResult":{"categories":{"performance":{"score":0.41}},"audits":{"largest-contentful-paint":{"displayValue":"5.1 s"}}}}`))
	}))
	defer api.Close()
	old := speedAPI
	speedAPI = api.URL
	defer func() { speedAPI = old }()
	pg := map[string]tp{}
	_, base, _ := serve(t, pg)
	pg["/"] = tp{body: `<a href="/b">Second page</a>`}
	pg["/b"] = tp{body: `x`}
	t.Setenv("SEODESK_DATA", t.TempDir())
	dir, _ := dataDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"speedKey":"K"}`), 0o600)
	s, _ := openStore(dir)
	x, err := s.add(base+"/", "")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: s, runs: map[string]*run{}, keys: openSecrets(dir)}
	a.moveSpeedKey()
	if a.speedKey() != "K" || s.settings().SpeedKey != "" {
		t.Error("the speed key was not moved to the locked file")
	}
	if err := a.begin(x.ID, Options{Limit: 10, Speed: true}); err != nil {
		t.Fatal(err)
	}
	done := func() *Progress {
		for i := 0; i < 200; i++ {
			if p := a.progress(x.ID); !p.Running {
				return p
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("did not finish")
		return nil
	}
	p := done()
	r, err := s.loadAudit(x.ID, p.AuditID)
	if err != nil || len(r.Speed) != 2 || r.Speed[0].Score != 41 || !strings.Contains(r.Speed[1].Err, "limit") || get(r, "psi_low") == nil {
		t.Fatal(p, err, r)
	}
	// An audit older than a week runs again by itself.
	s.mu.Lock()
	x.Weekly, x.Audits[0].Date = true, time.Now().Add(-8*24*time.Hour)
	s.mu.Unlock()
	go a.weekly()
	time.Sleep(300 * time.Millisecond)
	done()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(x.Audits) != 2 {
		t.Error("weekly audit did not run: ", len(x.Audits))
	}
}

func TestOlder(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.2", "0.3", true}, {"0.3", "0.3.1", true}, {"0.9", "0.10", true}, {"0.3.1", "0.3.1", false}, {"0.3.1", "0.3", false}} {
		if older(c.a, c.b) != c.want {
			t.Errorf("older(%s, %s) is not %v", c.a, c.b, c.want)
		}
	}
}
