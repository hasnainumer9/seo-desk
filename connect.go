package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// openBrowser shows a sign-in page in the user's normal browser, where they are already signed in.
var openBrowser = func(u string) error {
	if runtime.GOOS == "windows" {
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	}
	return nil
}

func (a *App) moveSpeedKey() {
	st := a.store.settings()
	if st.SpeedKey == "" {
		return
	}
	k := st.SpeedKey
	if a.keys.edit(func() { a.keys.V.Speed = k }) == nil {
		st.SpeedKey = ""
		b, _ := json.Marshal(st)
		writeFile(a.store.dir+string(os.PathSeparator)+"settings.json", b)
	}
}

func (a *App) speedKey() string {
	a.keys.mu.Lock()
	defer a.keys.mu.Unlock()
	return a.keys.V.Speed
}

// connections tells the screens what is connected. It never contains a key.
func (a *App) connections(id string) map[string]any {
	a.keys.mu.Lock()
	defer a.keys.mu.Unlock()
	v := a.keys.V
	ai := []map[string]any{}
	for _, p := range ais {
		k := v.AI[p.ID]
		m := map[string]any{"id": p.ID, "name": p.Name, "on": k != nil && k.Key != "", "use": v.Use == p.ID}
		if k != nil {
			m["model"] = k.Model
		}
		ai = append(ai, m)
	}
	out := map[string]any{"google": map[string]any{"kind": v.Google.Kind, "email": v.Google.Email, "on": v.Google.Kind == "service" || v.Google.Refresh != ""},
		"bing": v.Bing != "", "speed": v.Speed != "", "ai": ai, "lost": a.keys.lost, "claude": a.claudeSeen.Load()}
	if c := v.Sites[id]; c != nil {
		out["site"] = map[string]any{"gsc": c.GSC, "ga": c.GA, "gaName": c.GAName, "bing": c.Bing, "wp": c.WPPass != "", "wpUrl": c.WPURL, "wpUser": c.WPUser}
	} else {
		out["site"] = map[string]any{}
	}
	return out
}

func (a *App) connectRoutes(m *http.ServeMux) {
	type J = func(http.ResponseWriter, *http.Request)
	get := func(p string, f func(*http.Request, string) (any, error)) {
		m.HandleFunc(p, J(func(w http.ResponseWriter, r *http.Request) { v, err := f(r, r.PathValue("id")); reply(w, v, err) }))
	}
	post := func(p string, in func() any, f func(*http.Request, string, any) (any, error)) {
		m.HandleFunc(p, J(func(w http.ResponseWriter, r *http.Request) {
			x := in()
			if err := body(w, r, x); err != nil {
				reply(w, nil, err)
				return
			}
			v, err := f(r, r.PathValue("id"), x)
			reply(w, v, err)
		}))
	}
	type text struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		Extra string `json:"extra"`
	}
	nt := func() any { return &text{} }

	get("GET /api/connections/{id}", func(r *http.Request, id string) (any, error) { return a.connections(id), nil })
	post("POST /api/connections/{id}", nt, func(r *http.Request, id string, x any) (any, error) {
		t := x.(*text)
		t.Value = strings.TrimSpace(t.Value)
		ctx := r.Context()
		if _, err := a.siteOf(id); err != nil && (t.Name == "gsc" || t.Name == "ga" || t.Name == "bingsite" || t.Name == "wp" || t.Name == "wp-off") {
			return nil, err
		}
		var err error
		switch t.Name {
		case "google-file":
			if len(t.Value) > 20000 {
				return nil, errors.New("that file is too large")
			}
			_, err = a.setGoogleFile(t.Value)
		case "google-start":
			var u string
			if u, err = a.googleStart(a.base); err == nil {
				err = openBrowser(u)
				if os.Getenv("SEODESK_NO_OPEN") != "" {
					return u, err
				}
			}
		case "google-off":
			a.google.mu.Lock()
			a.google.token = ""
			a.google.mu.Unlock()
			err = a.keys.edit(func() { a.keys.V.Google = GoogleAuth{} })
		case "gsc":
			err = a.keys.editSite(id, func(c *SiteConn) { c.GSC = t.Value })
		case "ga":
			if t.Value != "" && !strings.HasPrefix(t.Value, "properties/") {
				return nil, errors.New("choose a property from the list")
			}
			err = a.keys.editSite(id, func(c *SiteConn) { c.GA, c.GAName = t.Value, t.Extra })
		case "bing":
			old := ""
			a.keys.edit(func() { old = a.keys.V.Bing; a.keys.V.Bing = t.Value })
			if t.Value != "" {
				if _, err = a.bingSites(ctx); err != nil {
					a.keys.edit(func() { a.keys.V.Bing = old })
				}
			}
		case "bingsite":
			err = a.keys.editSite(id, func(c *SiteConn) { c.Bing = t.Value })
		case "speed":
			err = a.keys.edit(func() { a.keys.V.Speed = t.Value })
		case "ai-key":
			p := findAI(t.Extra)
			if p == nil {
				return nil, errors.New("unknown AI")
			}
			l, e := p.models(ctx, t.Value)
			if e != nil {
				return nil, e
			}
			return l, a.keys.edit(func() { a.keys.V.AI[p.ID] = &AIKey{t.Value, l[0]}; a.keys.V.Use = p.ID })
		case "ai-model":
			err = a.keys.edit(func() {
				if k := a.keys.V.AI[t.Extra]; k != nil && t.Value != "" {
					k.Model = t.Value
				}
			})
		case "ai-use":
			err = a.keys.edit(func() {
				if k := a.keys.V.AI[t.Value]; k != nil {
					a.keys.V.Use = t.Value
				}
			})
		case "ai-off":
			err = a.keys.edit(func() {
				delete(a.keys.V.AI, t.Value)
				if a.keys.V.Use == t.Value {
					a.keys.V.Use = ""
					for _, p := range ais {
						if a.keys.V.AI[p.ID] != nil {
							a.keys.V.Use = p.ID
							break
						}
					}
				}
			})
		case "wp-start":
			var u string
			if u, err = a.wpStart(id, a.base); err == nil {
				err = openBrowser(u)
				if os.Getenv("SEODESK_NO_OPEN") != "" {
					return u, err
				}
			}
		case "wp-off":
			err = a.keys.editSite(id, func(c *SiteConn) { c.WPURL, c.WPUser, c.WPPass = "", "", "" })
		default:
			err = errors.New("unknown connection")
		}
		return true, err
	})
	get("GET /api/connections/{id}/choices/{what}", func(r *http.Request, id string) (any, error) {
		s, err := a.siteOf(id)
		if err != nil {
			return nil, err
		}
		var l []Choice
		best := ""
		switch r.PathValue("what") {
		case "gsc":
			l, err = a.gscSites(r.Context())
			best = matchSite(l, s.URL)
		case "ga":
			l, err = a.gaProps(r.Context())
		case "bing":
			l, err = a.bingSites(r.Context())
			best = matchSite(l, s.URL)
		case "models":
			p, k, e := a.currentAI()
			if e != nil {
				return nil, e
			}
			ms, e := p.models(r.Context(), k.Key)
			if err = e; err == nil {
				for _, x := range ms {
					l = append(l, Choice{x, x})
				}
			}
		default:
			err = errors.New("not found")
		}
		return map[string]any{"list": l, "best": best}, err
	})
	get("GET /api/connections/{id}/wp", func(r *http.Request, id string) (any, error) { v, err := a.wpStatus(r.Context(), id); return v, err })
	m.HandleFunc("POST /api/claude", a.claudeRoute)
	m.HandleFunc("GET /api/wordpress-plugin.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="seo-desk-connector.zip"`)
		w.Write(pluginZip())
	})
	m.HandleFunc("GET /api/claude.mcpb", func(w http.ResponseWriter, r *http.Request) {
		b, err := claudeBundle()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="SEO-Desk-for-Claude.mcpb"`)
		w.Write(b)
	})
	get("POST /api/sites/{id}/sync/{what}", func(r *http.Request, id string) (any, error) {
		f := map[string]func(context.Context, string) error{"gsc": a.syncGSC, "ga": a.syncGA, "bing": a.syncBing}[r.PathValue("what")]
		if f == nil {
			return nil, errors.New("not found")
		}
		return true, f(r.Context(), id)
	})
	type urls struct {
		URLs []string `json:"urls"`
		Text string   `json:"text"`
	}
	post("POST /api/sites/{id}/inspect", func() any { return &urls{} }, func(r *http.Request, id string, x any) (any, error) {
		return a.inspect(r.Context(), id, x.(*urls).URLs)
	})
	post("POST /api/sites/{id}/article", func() any { return &urls{} }, func(r *http.Request, id string, x any) (any, error) {
		s, err := a.siteOf(id)
		if err != nil {
			return nil, err
		}
		l := x.(*urls).URLs
		if len(l) != 1 || !sameSite(l[0], s.URL) {
			return nil, errors.New("that page is not on this website")
		}
		return readArticle(r.Context(), l[0])
	})
	// The draft is compared with pages the user chose and with a part of their own site.
	post("POST /api/sites/{id}/original", func() any { return &urls{} }, func(r *http.Request, id string, x any) (any, error) {
		in := x.(*urls)
		other, bad := map[string]string{}, 0
		var mu sync.Mutex
		var wg sync.WaitGroup
		gate := make(chan bool, 5)
		for _, u := range in.URLs[:min(len(in.URLs), 45)] {
			if p, err := url.Parse(u); err != nil || p.Scheme != "http" && p.Scheme != "https" {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				gate <- true
				defer func() { <-gate }()
				t, err := readArticle(r.Context(), u)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					bad++
				} else {
					other[u] = t.Text
				}
			}()
		}
		wg.Wait()
		if len(other) == 0 {
			return nil, errors.New("none of the pages to compare with could be opened")
		}
		p, c := copied(in.Text, other)
		return map[string]any{"unique": p, "copied": c[:min(len(c), 40)], "pages": len(other), "failed": bad}, nil
	})

	get("GET /api/sites/{id}/fixes", func(r *http.Request, id string) (any, error) {
		a.fixMu.Lock()
		defer a.fixMu.Unlock()
		l, err := a.fixList(id)
		out := []Fix{}
		for _, f := range l {
			out = append(out, f.public())
		}
		return out, err
	})
	post("POST /api/sites/{id}/fixes/plan", func() any { return &PlanIn{} }, func(r *http.Request, id string, x any) (any, error) { return a.plan(r.Context(), id, *x.(*PlanIn)) })
	type act struct {
		Do  string   `json:"do"`
		IDs []string `json:"ids"`
	}
	post("POST /api/sites/{id}/fixes/act", func() any { return &act{} }, func(r *http.Request, id string, x any) (any, error) {
		in := x.(*act)
		if in.Do != "apply" && in.Do != "undo" && in.Do != "skip" {
			return nil, errors.New("unknown action")
		}
		// Finish what was started even if the window closes half way.
		return a.act(context.WithoutCancel(r.Context()), id, in.Do, in.IDs)
	})
	type edit struct {
		ID   string `json:"id"`
		Text string `json:"text"`
		Off  []int  `json:"off"`
	}
	post("POST /api/sites/{id}/fixes/edit", func() any { return &edit{} }, func(r *http.Request, id string, x any) (any, error) {
		in := x.(*edit)
		return a.editFix(id, in.ID, in.Text, in.Off)
	})
	type ask struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	}
	post("POST /api/sites/{id}/ask", func() any { return &ask{} }, func(r *http.Request, id string, x any) (any, error) {
		in := x.(*ask)
		if in.Text == "" || len(in.Text) > 400000 {
			return nil, errors.New("there is nothing to send, or it is too long")
		}
		s, err := a.ask(r.Context(), aiRules, in.Text, nil)
		return map[string]string{"text": s}, err
	})
	post("POST /api/sites/{id}/wp-draft", func() any { return &struct{ Title, Text string }{} }, func(r *http.Request, id string, x any) (any, error) {
		in := x.(*struct{ Title, Text string })
		if strings.TrimSpace(in.Title) == "" || len(strings.Fields(in.Text)) < 20 {
			return nil, errors.New("give the article a title and at least 20 words first")
		}
		var p struct {
			ID   int    `json:"id"`
			Link string `json:"link"`
		}
		if err := a.wp(r.Context(), id, "POST", "/wp/v2/posts", map[string]any{"title": in.Title, "content": blocksHTML(in.Text, true), "status": "draft"}, &p); err != nil {
			return nil, err
		}
		return map[string]string{"edit": fmt.Sprintf("%s/wp-admin/post.php?post=%d&action=edit", a.keys.site(id).WPURL, p.ID)}, nil
	})

	// The two pages Google and WordPress send the browser back to.
	done := func(w http.ResponseWriter, what string, err error) {
		h, p := what+" is connected", "You can close this tab and go back to SEO Desk."
		if err != nil {
			h, p = what+" is not connected", cap1(err.Error())+"."
			w.WriteHeader(400)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><meta charset="utf-8"><title>%s</title><link rel="stylesheet" href="/style.css"><body class="solo"><main><h1>%s</h1><p>%s</p></main></body></html>`, html.EscapeString(h), html.EscapeString(h), html.EscapeString(p))
	}
	// On success the browser moves on at once, so the one-time code does not stay in its history.
	m.HandleFunc("GET /connected/google", func(w http.ResponseWriter, r *http.Request) {
		if err := a.googleFinish(r.Context(), r.URL.Query()); err != nil {
			done(w, "Google", err)
			return
		}
		http.Redirect(w, r, "/connected/google-ok", http.StatusSeeOther)
	})
	m.HandleFunc("GET /connected/wordpress", func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.wpFinish(r.URL.Query()); err != nil {
			done(w, "WordPress", err)
			return
		}
		http.Redirect(w, r, "/connected/wordpress-ok", http.StatusSeeOther)
	})
	m.HandleFunc("GET /connected/google-ok", func(w http.ResponseWriter, r *http.Request) { done(w, "Google", nil) })
	m.HandleFunc("GET /connected/wordpress-ok", func(w http.ResponseWriter, r *http.Request) { done(w, "WordPress", nil) })
}

// daily refreshes connected numbers once a day while the app is open.
func (a *App) daily() {
	for {
		time.Sleep(2 * time.Minute)
		a.store.mu.Lock()
		ids := []string{}
		for _, s := range a.store.Sites {
			ids = append(ids, s.ID)
		}
		a.store.mu.Unlock()
		for _, id := range ids {
			c := a.keys.site(id)
			for _, j := range []struct {
				on  bool
				key string
				f   func(context.Context, string) error
			}{{c.GSC != "", "gscsync", a.syncGSC}, {c.GA != "", "ga", a.syncGA}, {c.Bing != "", "bingsync", a.syncBing}} {
				if j.on && a.stale(id, j.key) {
					ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
					if err := j.f(ctx, id); err != nil {
						log.Print("daily refresh: ", err)
					}
					stop()
				}
			}
		}
		time.Sleep(3 * time.Hour)
	}
}
func (a *App) stale(id, key string) bool {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	d, err := a.store.doc(id)
	if err != nil {
		return false
	}
	var at string
	if json.Unmarshal(d.Data[key], &at) != nil {
		var x struct {
			At string `json:"at"`
		}
		json.Unmarshal(d.Data[key], &x)
		at = x.At
	}
	t, err := time.Parse(time.RFC3339, at)
	return err != nil || time.Since(t) > 22*time.Hour
}

// testAPIs points every outside service at a local stand-in. It only works in test mode.
func testAPIs(base string) {
	googleLogin, googleToken, gscAPI, inspectAPI = base+"/login", base+"/token", base+"/gsc", base+"/inspect"
	gaAdmin, gaData, bingAPI, speedAPI = base+"/gaadmin", base+"/gadata", base+"/bing", base+"/psi"
	for i := range ais {
		ais[i].Base = base + "/" + ais[i].ID
	}
}
