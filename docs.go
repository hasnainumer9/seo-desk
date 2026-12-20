package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// A Doc holds every table and note of one site (or of one workspace, for the budget).
type Row = map[string]any
type Doc struct {
	Rev  int                        `json:"rev"`
	Tabs map[string][]Row           `json:"tabs"`
	Data map[string]json.RawMessage `json:"data"`
}
type Op struct {
	Op    string          `json:"op"` // add, set, del, data
	Tab   string          `json:"tab,omitempty"`
	ID    string          `json:"id,omitempty"`
	At    *int            `json:"at,omitempty"`
	Row   Row             `json:"row,omitempty"`
	Vals  Row             `json:"vals,omitempty"`
	Key   string          `json:"key,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Skill struct {
	Name string `json:"name"`
	Text string `json:"text"`
}
type Settings struct {
	Name     string   `json:"name"`
	People   []string `json:"people"`
	Theme    string   `json:"theme"`
	SpeedKey string   `json:"speedKey"`
	Skills   []Skill  `json:"skills"`
	Toured   bool     `json:"toured"`
}

const mainWorkspace = "ws-main"

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func (d *Doc) apply(ops []Op) error {
	for i, o := range ops {
		fail := func(s string) error { return fmt.Errorf("change %d: %s", i+1, s) }
		if o.Op == "data" {
			if !nameRE.MatchString(o.Key) {
				return fail("bad name")
			}
			if len(o.Value) == 0 || string(o.Value) == "null" {
				delete(d.Data, o.Key)
			} else {
				d.Data[o.Key] = o.Value
			}
			continue
		}
		if !nameRE.MatchString(o.Tab) {
			return fail("bad tab name")
		}
		rows := d.Tabs[o.Tab]
		at := -1
		for j, r := range rows {
			if r["id"] == o.ID {
				at = j
				break
			}
		}
		switch o.Op {
		case "add":
			id, _ := o.Row["id"].(string)
			if !nameRE.MatchString(id) {
				return fail("the row has no id")
			}
			for _, r := range rows {
				if r["id"] == id {
					return fail("that row already exists")
				}
			}
			n := len(rows)
			if o.At != nil && *o.At >= 0 && *o.At < n {
				n = *o.At
			}
			rows = append(rows, nil)
			copy(rows[n+1:], rows[n:])
			rows[n] = o.Row
		case "set":
			if at < 0 {
				return fail("that row is gone")
			}
			for k, v := range o.Vals {
				if k == "id" {
					continue
				}
				if v == nil || v == "" {
					delete(rows[at], k)
				} else {
					rows[at][k] = v
				}
			}
		case "del":
			if o.Tab == "ailog" {
				return fail("work log entries are kept for good")
			}
			if at < 0 {
				return fail("that row is gone")
			}
			rows = append(rows[:at:at], rows[at+1:]...)
		default:
			return fail("unknown change")
		}
		d.Tabs[o.Tab] = rows
	}
	d.Rev++
	return nil
}

func (s *Store) docPath(id string) string { return filepath.Join(s.dir, "docs", id+".json") }

// doc loads a document. The caller holds s.mu.
func (s *Store) doc(id string) (*Doc, error) {
	if d := s.docs[id]; d != nil {
		return d, nil
	}
	known := s.find(id) != nil
	for _, w := range s.Workspaces {
		known = known || w.ID == id
	}
	if !known {
		return nil, errors.New("not found")
	}
	d := &Doc{}
	b, err := os.ReadFile(s.docPath(id))
	if err == nil {
		err = json.Unmarshal(b, d)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the saved data: %w", err)
	}
	if d.Tabs == nil {
		d.Tabs = map[string][]Row{}
	}
	if d.Data == nil {
		d.Data = map[string]json.RawMessage{}
	}
	s.docs[id] = d
	return d, nil
}

// change applies all the changes or none of them.
func (s *Store) change(id string, ops []Op) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.doc(id)
	if err != nil {
		return 0, err
	}
	b, err := json.Marshal(d)
	if err != nil {
		return 0, err
	}
	n := &Doc{}
	if err := json.Unmarshal(b, n); err != nil {
		return 0, err
	}
	if n.Tabs == nil {
		n.Tabs = map[string][]Row{}
	}
	if n.Data == nil {
		n.Data = map[string]json.RawMessage{}
	}
	if err := n.apply(ops); err != nil {
		return 0, err
	}
	if b, err = json.Marshal(n); err != nil {
		return 0, err
	}
	if err := writeFile(s.docPath(id), b); err != nil {
		return 0, err
	}
	s.docs[id] = n
	return n.Rev, nil
}

func (s *Store) settings() Settings {
	v := Settings{Theme: "light"}
	if b, err := os.ReadFile(filepath.Join(s.dir, "settings.json")); err == nil {
		json.Unmarshal(b, &v)
	}
	return v
}

// livePages reads the sitemap of a site, without crawling it.
func livePages(r *http.Request, site string) ([]string, error) {
	c := &Crawler{update: func(string, int, int, string) {}, client: newClient(), sitemap: map[string]bool{}}
	c.interval = 100 * time.Millisecond
	f, final := c.getFollow(r.Context(), site, 1<<16)
	if f.err != nil {
		return nil, fmt.Errorf("could not open the site: %s", errText(f.err))
	}
	c.host = bareHost(final)
	u, _ := url.Parse(final)
	origin := u.Scheme + "://" + u.Host
	c.robots = &Robots{}
	if rf, _ := c.getFollow(r.Context(), origin+"/robots.txt", 1<<20); rf.err == nil && rf.status == 200 {
		c.robots = parseRobots(string(rf.body))
	}
	c.readSitemaps(r.Context(), origin)
	if len(c.smFiles) == 0 {
		return nil, errors.New("no sitemap was found on the site")
	}
	out := sortedKeys(c.sitemap)
	return out, nil
}

func body(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<20)).Decode(v); err != nil {
		return errors.New("the request could not be read")
	}
	return nil
}

func (a *App) docRoutes(m *http.ServeMux) {
	st := a.store
	m.HandleFunc("GET /api/docs/{id}", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		d, err := st.doc(r.PathValue("id"))
		reply(w, d, err)
	})
	m.HandleFunc("GET /api/docs/{id}/rev", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		d, err := st.doc(r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, d.Rev, nil)
	})
	m.HandleFunc("POST /api/docs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var ops []Op
		if err := body(w, r, &ops); err != nil {
			reply(w, nil, err)
			return
		}
		rev, err := st.change(r.PathValue("id"), ops)
		reply(w, rev, err)
	})
	m.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) { reply(w, st.settings(), nil) })
	m.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		v := Settings{}
		err := body(w, r, &v)
		if err == nil {
			b, _ := json.MarshalIndent(v, "", " ")
			err = writeFile(filepath.Join(st.dir, "settings.json"), b)
		}
		reply(w, v, err)
	})
	m.HandleFunc("GET /api/workspaces", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		reply(w, st.Workspaces, nil)
	})
	m.HandleFunc("POST /api/workspaces", func(w http.ResponseWriter, r *http.Request) {
		var in Workspace
		if err := body(w, r, &in); err != nil {
			reply(w, nil, err)
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" {
			reply(w, nil, errors.New("give the workspace a name"))
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		for _, x := range st.Workspaces {
			if x.ID == in.ID {
				x.Name = in.Name
				reply(w, x, st.save())
				return
			}
		}
		x := &Workspace{ID: "ws-" + newID(), Name: in.Name}
		st.Workspaces = append(st.Workspaces, x)
		reply(w, x, st.save())
	})
	m.HandleFunc("DELETE /api/workspaces/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		st.mu.Lock()
		defer st.mu.Unlock()
		for _, s := range st.Sites {
			if s.Workspace == id {
				reply(w, nil, errors.New("remove or move its sites first"))
				return
			}
		}
		if len(st.Workspaces) < 2 {
			reply(w, nil, errors.New("you need at least one workspace"))
			return
		}
		for i, x := range st.Workspaces {
			if x.ID == id {
				st.Workspaces = append(st.Workspaces[:i:i], st.Workspaces[i+1:]...)
				os.Remove(st.docPath(id))
				delete(st.docs, id)
				reply(w, true, st.save())
				return
			}
		}
		reply(w, nil, errors.New("not found"))
	})
	m.HandleFunc("POST /api/sites/{id}/options", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Weekly    *bool   `json:"weekly"`
			Workspace *string `json:"workspace"`
		}
		if err := body(w, r, &in); err != nil {
			reply(w, nil, err)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		s := st.find(r.PathValue("id"))
		if s == nil {
			reply(w, nil, errors.New("site not found"))
			return
		}
		if in.Weekly != nil {
			s.Weekly = *in.Weekly
		}
		if in.Workspace != nil {
			for _, x := range st.Workspaces {
				if x.ID == *in.Workspace {
					s.Workspace = x.ID
				}
			}
		}
		reply(w, true, st.save())
	})
	m.HandleFunc("GET /api/sites/{id}/live", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		s := st.find(r.PathValue("id"))
		st.mu.Unlock()
		if s == nil {
			reply(w, nil, errors.New("site not found"))
			return
		}
		v, err := livePages(r, s.URL)
		reply(w, v, err)
	})
	m.HandleFunc("GET /api/workspaces/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		type out struct {
			Site *Site `json:"site,omitempty"`
			Doc  *Doc  `json:"doc"`
		}
		id, name := r.PathValue("id"), ""
		for _, x := range st.Workspaces {
			if x.ID == id {
				name = x.Name
			}
		}
		wd, err := st.doc(id)
		if err != nil || name == "" {
			http.Error(w, "not found", 404)
			return
		}
		res := map[string]any{"app": "MetaTag SEO Desk " + version, "workspace": name, "budget": wd}
		sites := []out{}
		for _, s := range st.Sites {
			if s.Workspace == id {
				d, err := st.doc(s.ID)
				if err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				sites = append(sites, out{s, d})
			}
		}
		res["sites"] = sites
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="seo-desk-workspace-`+time.Now().Format("2006-01-02")+`.json"`)
		json.NewEncoder(w).Encode(res)
	})
}

// weekly starts due audits while the app is open, one at a time.
func (a *App) weekly() {
	for {
		a.store.mu.Lock()
		type job struct {
			id string
			o  Options
		}
		var due []job
		for _, s := range a.store.Sites {
			if s.Weekly && len(s.Audits) > 0 && time.Since(s.Audits[0].Date) > 7*24*time.Hour {
				due = append(due, job{s.ID, Options{Limit: 300, Outgoing: true, Images: true}})
				if x, err := a.store.loadAudit(s.ID, s.Audits[0].ID); err == nil {
					due[len(due)-1].o = x.Options
				}
			}
		}
		a.store.mu.Unlock()
		a.mu.Lock()
		busy := false
		for _, r := range a.runs {
			busy = busy || r.Running
		}
		a.mu.Unlock()
		if !busy {
			for _, j := range due {
				if p := a.progress(j.id); p != nil && p.Error != "" {
					continue // failed since the app was opened: do not hammer the site
				}
				a.begin(j.id, j.o)
				break
			}
		}
		time.Sleep(5 * time.Minute)
	}
}

// Speed is one Google PageSpeed result for phones.
type Speed struct {
	URL   string `json:"url"`
	Score int    `json:"score"`
	LCP   string `json:"lcp"`
	CLS   string `json:"cls"`
	TBT   string `json:"tbt"`
	FCP   string `json:"fcp"`
	Err   string `json:"err,omitempty"`
}

var speedAPI = "https://www.googleapis.com/pagespeedonline/v5/runPagespeed"

func (c *Crawler) speedTest(r *http.Request, key string) {
	in := map[string]int{}
	for _, u := range c.order {
		for _, l := range c.pages[u].links {
			if p := c.pages[l.URL]; l.Internal && p != nil && p.Indexable() && l.URL != c.start {
				in[l.URL]++
			}
		}
	}
	list := []string{}
	for u := range in {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool {
		return in[list[i]] > in[list[j]] || in[list[i]] == in[list[j]] && list[i] < list[j]
	})
	list = append([]string{c.start}, list[:min(2, len(list))]...)
	cl := &http.Client{Timeout: 100 * time.Second, Transport: c.client.Transport}
	for i, u := range list {
		c.update("Testing speed with Google", i, len(list), u)
		s := Speed{URL: u}
		q := url.Values{"url": {u}, "strategy": {"mobile"}, "category": {"performance"}}
		if key != "" {
			q.Set("key", key)
		}
		req, _ := http.NewRequestWithContext(r.Context(), "GET", speedAPI+"?"+q.Encode(), nil)
		res, err := cl.Do(req)
		if err != nil {
			s.Err = "Google did not answer"
			c.speed = append(c.speed, s)
			continue
		}
		var v struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			R struct {
				Cat map[string]struct {
					Score float64 `json:"score"`
				} `json:"categories"`
				Aud map[string]struct {
					V string `json:"displayValue"`
				} `json:"audits"`
			} `json:"lighthouseResult"`
		}
		var buf bytes.Buffer
		buf.ReadFrom(http.MaxBytesReader(nil, res.Body, 30<<20))
		res.Body.Close()
		err = json.Unmarshal(buf.Bytes(), &v)
		switch {
		case res.StatusCode == 429:
			s.Err = "Google's free limit was reached. Add your own free PageSpeed key in Settings."
		case err != nil || res.StatusCode != 200:
			s.Err = "Google could not test this page"
			if v.Error.Message != "" {
				s.Err = trunc(v.Error.Message, 160)
			}
		default:
			s.Score = int(v.R.Cat["performance"].Score*100 + .5)
			s.LCP, s.CLS = v.R.Aud["largest-contentful-paint"].V, v.R.Aud["cumulative-layout-shift"].V
			s.TBT, s.FCP = v.R.Aud["total-blocking-time"].V, v.R.Aud["first-contentful-paint"].V
		}
		c.speed = append(c.speed, s)
	}
}
