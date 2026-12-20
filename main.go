package main

import (
	"context"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const version = "0.4"
const basePort = 47321

//go:embed web
var webFS embed.FS

type run struct {
	Progress
	cancel context.CancelFunc
}
type App struct {
	store *Store
	mu    sync.Mutex
	runs  map[string]*run
	quit  chan struct{}
	once  sync.Once

	keys      *Secrets
	google    googleState
	wpWait    sync.Mutex
	wpPending wpPending
	fixMu     sync.Mutex
	base      string

	claudeSeen atomic.Int64 // when Claude last used the direct connection
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--mcp" {
		serveClaude(os.Stdin, os.Stdout)
		return
	}
	if t := os.Getenv("SEODESK_TEST_API"); t != "" && os.Getenv("SEODESK_ALLOW_PRIVATE") == "1" {
		testAPIs(t)
	}
	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	if f, err := os.OpenFile(filepath.Join(dir, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil && runtime.GOOS == "windows" {
		log.SetOutput(f)
	}
	var ln net.Listener
	for p := basePort; p < basePort+10; p++ {
		base := fmt.Sprintf("http://127.0.0.1:%d", p)
		if v := runningVersion(base); v != "" && !replaceOlder(base, v) {
			openWindow(base)
			return
		}
		if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			break
		}
	}
	if ln == nil {
		log.Fatal("no free port: ", err)
	}
	st, err := openStore(dir)
	if err != nil {
		log.Fatal("could not read saved sites: ", err)
	}
	app := &App{store: st, runs: map[string]*run{}, quit: make(chan struct{}), keys: openSecrets(dir), base: "http://" + ln.Addr().String()}
	app.moveSpeedKey()
	srv := &http.Server{Handler: app.guard(ln.Addr().String(), app.routes()), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	go app.weekly()
	go app.daily()
	url := "http://" + ln.Addr().String()
	log.Print("running at ", url)
	if os.Getenv("SEODESK_NO_OPEN") == "" {
		openWindow(url)
	}
	<-app.quit
	time.Sleep(300 * time.Millisecond)
	srv.Close()
}

// runningVersion tells which SEO Desk, if any, already answers at this address.
func runningVersion(base string) string {
	c := http.Client{Timeout: 400 * time.Millisecond}
	r, err := c.Get(base + "/api/ping")
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	return r.Header.Get("X-SEO-Desk")
}

// replaceOlder closes an older copy left in the background, so opening a new version
// never shows the old one. A copy that is in the middle of an audit is left alone.
func replaceOlder(base, v string) bool {
	if !older(v, version) {
		return false
	}
	c := http.Client{Timeout: 3 * time.Second}
	if r, err := c.Get(base + "/api/sites"); err == nil {
		var sites []struct {
			Run *Progress `json:"run"`
		}
		json.NewDecoder(r.Body).Decode(&sites)
		r.Body.Close()
		for _, s := range sites {
			if s.Run != nil && s.Run.Running {
				return false
			}
		}
	}
	q, _ := http.NewRequest("POST", base+"/api/quit", nil)
	q.Header.Set("X-SEO-Desk", "1")
	if r, err := c.Do(q); err == nil {
		r.Body.Close()
	}
	for i := 0; i < 50 && runningVersion(base) != ""; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// older compares versions such as 0.3 and 0.3.1 number by number.
func older(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m < n
		}
	}
	return false
}

// openWindow prefers Edge's app mode, which looks like a normal program window.
func openWindow(url string) {
	if runtime.GOOS != "windows" {
		for _, c := range []string{"open", "xdg-open"} {
			if exec.Command(c, url).Start() == nil {
				return
			}
		}
		return
	}
	for _, e := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		p := filepath.Join(os.Getenv(e), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(p); err == nil && exec.Command(p, "--app="+url, "--window-size=1360,880").Start() == nil {
			return
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// guard keeps other websites open in the browser from reaching this local server.
func (a *App) guard(addr string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:"+port && r.Host != "localhost:"+port {
			http.Error(w, "forbidden", 403)
			return
		}
		if s := r.Header.Get("Sec-Fetch-Site"); strings.HasPrefix(r.URL.Path, "/api/") && (s == "cross-site" || s == "same-site") {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != "GET" && r.Header.Get("X-SEO-Desk") != "1" {
			http.Error(w, "forbidden", 403)
			return
		}
		h := w.Header()
		h.Set("X-SEO-Desk", version)
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(400)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()
	web, _ := fs.Sub(webFS, "web")
	m.Handle("GET /", http.FileServer(http.FS(web)))
	m.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { reply(w, version, nil) })
	m.HandleFunc("GET /api/rules", func(w http.ResponseWriter, r *http.Request) { reply(w, ruleList, nil) })
	m.HandleFunc("GET /api/sites", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			*Site
			Run     *Progress       `json:"run,omitempty"`
			Meta    json.RawMessage `json:"meta,omitempty"`
			Planned int             `json:"planned"`
			Live    int             `json:"live"`
		}
		out := []row{}
		a.store.mu.Lock()
		defer a.store.mu.Unlock()
		for _, s := range a.store.Sites {
			x := row{Site: s, Run: a.progress(s.ID)}
			if d, err := a.store.doc(s.ID); err == nil {
				x.Meta, x.Planned = d.Data["meta"], len(d.Tabs["map"])
				for _, p := range d.Tabs["map"] {
					if p["stage"] == "published" || p["stage"] == "update" {
						x.Live++
					}
				}
			}
			out = append(out, x)
		}
		reply(w, out, nil)
	})
	m.HandleFunc("POST /api/sites", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ URL, Workspace string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in)
		u, err := cleanInput(in.URL)
		if err != nil {
			reply(w, nil, err)
			return
		}
		s, err := a.store.add(u, in.Workspace)
		reply(w, s, err)
	})
	m.HandleFunc("DELETE /api/sites/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.stop(r.PathValue("id"))
		id := r.PathValue("id")
		err := a.store.remove(id)
		if err == nil {
			os.Remove(a.fixFile(id))
			err = a.keys.edit(func() { delete(a.keys.V.Sites, id) })
		}
		reply(w, true, err)
	})
	m.HandleFunc("POST /api/sites/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		var o Options
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&o)
		reply(w, true, a.begin(r.PathValue("id"), o))
	})
	m.HandleFunc("POST /api/sites/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		a.stop(r.PathValue("id"))
		reply(w, true, nil)
	})
	m.HandleFunc("GET /api/sites/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		p := a.progress(r.PathValue("id"))
		if p == nil {
			p = &Progress{}
		}
		reply(w, p, nil)
	})
	m.HandleFunc("GET /api/sites/{id}/audits/{audit}", func(w http.ResponseWriter, r *http.Request) {
		x, err := a.store.loadAudit(r.PathValue("id"), r.PathValue("audit"))
		reply(w, x, err)
	})
	m.HandleFunc("GET /api/sites/{id}/audits/{audit}/{file}", a.export)
	a.docRoutes(m)
	a.connectRoutes(m)
	m.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		reply(w, true, nil)
		a.once.Do(func() { close(a.quit) })
	})
	return m
}

func (a *App) progress(id string) *Progress {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.runs[id]; r != nil {
		p := r.Progress
		return &p
	}
	return nil
}
func (a *App) stop(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.runs[id]; r != nil && r.Running {
		r.cancel()
	}
}

func (a *App) begin(id string, o Options) error {
	a.store.mu.Lock()
	s := a.store.find(id)
	a.store.mu.Unlock()
	if s == nil {
		return errors.New("site not found")
	}
	o.Limit = min(max(o.Limit, 10), 1000)
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.runs[id]; r != nil && r.Running {
		return errors.New("an audit of this site is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{Progress: Progress{Running: true, Phase: "Starting", Limit: o.Limit}, cancel: cancel}
	a.runs[id] = r
	set := func(f func(*Progress)) { a.mu.Lock(); f(&r.Progress); a.mu.Unlock() }
	go func() {
		defer cancel()
		defer func() {
			if e := recover(); e != nil {
				log.Print("audit failed: ", e)
				set(func(p *Progress) { p.Running, p.Error = false, "the audit failed because of a fault in the app" })
			}
		}()
		began := time.Now()
		c := &Crawler{opt: o, speedKey: a.speedKey(), update: func(ph string, done, found int, cur string) {
			set(func(p *Progress) { p.Phase, p.Done, p.Found, p.Current = ph, done, found, cur })
		}}
		err := c.Run(ctx, s.URL)
		var res *Audit
		if err == nil {
			set(func(p *Progress) { p.Phase = "Writing the report" })
			res = analyse(c, o, began)
			err = a.store.saveAudit(id, res)
		}
		set(func(p *Progress) {
			p.Running = false
			if err != nil {
				p.Error = err.Error()
			} else {
				p.AuditID = res.ID
			}
		})
	}()
	return nil
}

// cell stops a spreadsheet from running text found on a website as a formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (a *App) export(w http.ResponseWriter, r *http.Request) {
	x, err := a.store.loadAudit(r.PathValue("id"), r.PathValue("audit"))
	kind := strings.TrimSuffix(r.PathValue("file"), ".csv")
	if err != nil || (kind != "issues" && kind != "pages") {
		http.Error(w, "not found", 404)
		return
	}
	name := fmt.Sprintf("%s-%s-%s.csv", strings.ReplaceAll(x.Site, ":", "-"), kind, x.Date.Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write([]byte("\ufeff"))
	c := csv.NewWriter(w)
	put := func(v ...any) {
		row := make([]string, len(v))
		for i, e := range v {
			row[i] = cell(fmt.Sprint(e))
		}
		c.Write(row)
	}
	if kind == "issues" {
		put("Level", "Category", "Issue", "Page", "Detail", "Linked from", "How to fix")
		for _, i := range x.Issues {
			for _, t := range i.Items {
				put(i.Level, i.Group, i.Title, t.URL, t.Detail, strings.Join(t.Sources, " "), i.Fix)
			}
		}
	} else {
		put("Page", "Status", "Title", "Title length", "Meta description", "H1", "Words", "Clicks from home", "Links in", "Links out (internal)", "Links out (external)", "Images", "Indexable", "Canonical", "Schema", "Response ms", "Size KB", "In sitemap", "Redirects to", "Issues")
		for _, p := range x.PageList {
			d, h, k, depth := "", "", "", fmt.Sprint(p.Depth)
			if len(p.Descs) > 0 {
				d = p.Descs[0]
			}
			if len(p.H1) > 0 {
				h = p.H1[0]
			}
			if len(p.Canonicals) > 0 {
				k = p.Canonicals[0]
			}
			if p.Depth < 0 {
				depth = ""
			}
			put(p.URL, p.Status, p.Title(), len([]rune(p.Title())), d, h, p.Words, depth, p.InlinkCount, p.OutInternal, p.OutExternal, p.ImageCount, p.Indexable(), k, strings.Join(p.Schema, " "), p.TTFB, p.Bytes>>10, p.InSitemap, p.Redirect, len(p.Issues))
		}
	}
	c.Flush()
}
