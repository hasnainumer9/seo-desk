package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const lorem = "Our licensed team repairs wiring across the whole county and explains every step before any work begins so there are no surprises. "

func long(seed string, n int) string { return strings.Repeat(seed+" "+lorem, n) }

type tp struct {
	head, body string
	code       int
	loc        string
	hdr        map[string]string
	typ        string
}

func serve(t *testing.T, pages map[string]tp) (*httptest.Server, string, *[]string) {
	hits, mu := &[]string{}, sync.Mutex{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), botName) {
			mu.Lock()
			*hits = append(*hits, r.Method+" "+r.URL.RequestURI())
			mu.Unlock()
		}
		p, ok := pages[r.URL.RequestURI()]
		if !ok {
			w.WriteHeader(404)
			fmt.Fprint(w, "<html><title>nope</title>")
			return
		}
		for k, v := range p.hdr {
			w.Header().Set(k, v)
		}
		if p.loc != "" {
			w.Header().Set("Location", p.loc)
			w.WriteHeader(p.code)
			return
		}
		typ := p.typ
		if typ == "" {
			typ = "text/html; charset=utf-8"
		}
		w.Header().Set("Content-Type", typ)
		if p.code != 0 {
			w.WriteHeader(p.code)
		}
		if typ != "text/html; charset=utf-8" || strings.HasPrefix(p.body, "<html") {
			fmt.Fprint(w, p.body)
			return
		}
		fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta name="viewport" content="width=device-width">%s</head><body>%s</body></html>`, p.head, p.body)
	}))
	t.Cleanup(s.Close)
	os.Setenv("SEODESK_ALLOW_PRIVATE", "1")
	return s, strings.Replace(s.URL, "127.0.0.1", "localhost", 1), hits
}
func audit(t *testing.T, u string, limit int) *Audit {
	c := &Crawler{opt: Options{Limit: limit, Outgoing: true, Images: true}, update: func(string, int, int, string) {}}
	b := time.Now()
	if err := c.Run(context.Background(), u+"/"); err != nil {
		t.Fatal(err)
	}
	return analyse(c, c.opt, b)
}
func get(a *Audit, id string) *Issue {
	for i := range a.Issues {
		if a.Issues[i].ID == id {
			return &a.Issues[i]
		}
	}
	return nil
}

func TestPlanted(t *testing.T) {
	var base, ext string
	pg := map[string]tp{}
	s, b, hits := serve(t, pg)
	base, ext = b, s.URL
	big, huge := strings.Repeat("x", 150<<10), strings.Repeat("x", 600<<10)
	pg["/robots.txt"] = tp{typ: "text/plain", body: "User-agent: *\nDisallow: /private\nSitemap: " + base + "/sm.xml"}
	pg["/sm.xml"] = tp{typ: "application/xml", body: "<urlset><url><loc>" + base + "/</loc></url><url><loc>" + base + "/orphan</loc></url><url><loc>" + base + "/old</loc></url><url><loc>" + base + "/hidden</loc></url></urlset>"}
	links := ""
	for _, l := range []string{"/gone", "/boom", "/denied", "/old", "/loop1", "/chain1", "/private/x", "/Upper_case", "/q?a=1", "//dbl", "/dupA", "/dupB", "/multi", "/empty", "/hidden", "/canonother", "/canonbad", "/canontwo", "/schema", "/local", "/goodproduct", "/d1", "/hl", "/hl2", "/heavy", "/imgs", "/t1", "/t2", "/t3", "/t4", "/t5", "/" + strings.Repeat("a", 120), "/caf%C3%A9", "/cart?add-to-cart=5", "/logout"} {
		if l == "//dbl" {
			l = base + "//dbl"
		}
		links += `<a href="` + l + `">Link to ` + strings.Trim(l, "/") + `</a> `
	}
	pg["/"] = tp{head: `<title>Home</title><meta name=description content="short"><meta name=keywords content=a>`,
		body: `<h1>Welcome</h1>` + links + `<a href="/dupA">click here</a><a href="/dupB"></a><a href="/multi" rel=nofollow>Multi</a><a href="/file.pdf">Price list</a><a href="` + ext + `/extgone">Source</a><a href="` + ext + `/extok">Fine</a><a href="http://nope.invalid/">Dead domain</a>`}
	pg["/extok"] = tp{body: "ok"}
	pg["/boom"] = tp{code: 500}
	pg["/denied"] = tp{code: 403}
	pg["/old"] = tp{code: 301, loc: "/dupA"}
	pg["/loop1"] = tp{code: 302, loc: "/loop2"}
	pg["/loop2"] = tp{code: 302, loc: "/loop1"}
	pg["/chain1"] = tp{code: 301, loc: "/chain2"}
	pg["/chain2"] = tp{code: 301, loc: "/dupA"}
	for _, p := range []string{"/Upper_case", "/q?a=1", "//dbl", "/orphan", "/" + strings.Repeat("a", 120), "/caf%C3%A9"} {
		pg[p] = tp{head: "<title>Page for " + p + "</title>", body: "<h1>" + p + "</h1>" + long(p, 20)}
	}
	dup := `<title>The very same title on both of these pages here</title><meta name=description content="` + strings.Repeat("Same description. ", 12) + `">`
	pg["/dupA"] = tp{head: dup, body: "<h1>Same</h1>" + long("same", 20)}
	pg["/dupB"] = tp{head: dup, body: "<h1>Same</h1>" + long("same", 20)}
	pg["/multi"] = tp{head: `<title>One ` + strings.Repeat("long ", 14) + `</title><title>Two</title><meta name=description content="a"><meta name=description content="b">`, body: "<h1>" + strings.Repeat("heading ", 12) + "</h1><h1>Two</h1>"}
	pg["/empty"] = tp{body: "<html><body><p>hi</p>"}
	pg["/hidden"] = tp{hdr: map[string]string{"X-Robots-Tag": "noindex, nofollow"}, head: "<title>Hidden</title>", body: "x"}
	pg["/canonother"] = tp{head: `<link rel=canonical href="/dupA">`, body: "x"}
	pg["/canonbad"] = tp{head: `<link rel=canonical href="/gone">`, body: "x"}
	pg["/canontwo"] = tp{head: `<link rel=canonical href="/canontwo"><link rel=canonical href="/dupA">`, body: "x"}
	pg["/schema"] = tp{head: `<script type="application/ld+json">{"@type":"Product",}</script>`, body: "x"}
	pg["/local"] = tp{head: `<script type="application/ld+json">{"@graph":[{"@type":["Plumber"],"name":"Bob"},{"@type":"Product","name":"P","offers":{"price":0}}]}</script>`, body: "x"}
	pg["/goodproduct"] = tp{head: `<script type="application/ld+json">{"@type":"Product","name":"P","offers":{"price":0,"priceCurrency":"USD","availability":"InStock"}}</script>`, body: "x"}
	pg["/d1"] = tp{body: `<a href="/d2">Deeper page</a>`}
	pg["/d2"] = tp{body: `<a href="/d3">Deeper page</a>`}
	pg["/d3"] = tp{body: `<a href="/d4">Deeper page</a>`}
	pg["/d4"] = tp{body: "deep"}
	pg["/hl"] = tp{head: `<link rel=alternate hreflang=en-UK href="/hl2">`, body: "x"}
	pg["/hl2"] = tp{body: "x"}
	many := ""
	for i := 0; i < 160; i++ {
		many += `<a href="/dupA">Item</a>`
	}
	pg["/heavy"] = tp{body: many + "<script>" + strings.Repeat("y", 520<<10) + "</script>" + long("heavy", 20)}
	pg["/imgs"] = tp{body: `<img src="/big.jpg"><img src="/huge.jpg" alt="h"><img src="/missing.png" alt="` + strings.Repeat("alt ", 30) + `"><img src="data:image/gif;base64,xx" data-src="/ok.png" alt="" width=1 height=1>`}
	pg["/big.jpg"] = tp{typ: "image/jpeg", body: big}
	pg["/huge.jpg"] = tp{typ: "image/jpeg", body: huge}
	pg["/ok.png"] = tp{typ: "image/png", body: "x"}
	for i := 1; i < 6; i++ {
		pg[fmt.Sprintf("/t%d", i)] = tp{body: fmt.Sprintf("<h2>Services</h2><h2>Why us</h2><h2>Contact</h2> City %d", i)}
	}
	_ = hits

	a := audit(t, base, 500)
	// Not reachable on a local plain-http test site, covered in TestUnits or by hand.
	skip := map[string]bool{"psi_low": true, "http_open": true, "mixed": true, "hsts": true, "no_answer": true, "slow": true, "robots_5xx": true, "robots_all": true, "robots_none": true, "sm_none": true, "home_noindex": true}
	for _, r := range ruleList {
		if i := get(a, r.ID); i == nil && !skip[r.ID] {
			t.Errorf("planted problem not found: %s", r.ID)
		}
	}
	want := map[string]int{"http_4xx": 1, "http_5xx": 1, "access_denied": 1, "redirect_loop": 2, "redirect_chain": 1, "robots_blocked": 1, "title_multi": 1, "content_dup": 2, "template": 5, "orphan": 1, "deep": 1, "canon_bad": 1, "canon_other": 1, "canon_multi": 1, "schema_broken": 1, "schema_fields": 1, "ext_broken": 2, "file_broken": 1, "img_broken": 1, "img_big": 1, "sm_bad": 2, "noindex": 1, "img_alt": 1, "anchor_empty": 1, "lang_bad": 1}
	for k, n := range want {
		if i := get(a, k); i != nil && i.Count != n {
			t.Errorf("%s: got %d want %d: %+v", k, i.Count, n, i.Items)
		}
	}
	for _, h := range *hits {
		if strings.Contains(h, "add-to-cart") || strings.Contains(h, "logout") || strings.Contains(h, "/private") {
			t.Error("opened an address it must not: ", h)
		}
	}
	t.Log("score ", a.Score, " pages ", a.Pages, " issues ", len(a.Issues))
	if os.Getenv("KEEP") != "" {
		os.WriteFile("/tmp/base", []byte(base), 0o644)
		time.Sleep(10 * time.Minute)
	}
}

func TestCleanAndLimits(t *testing.T) {
	pg := map[string]tp{}
	_, base, hits := serve(t, pg)
	hd := map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY"}
	mk := func(path, name string) tp {
		return tp{hdr: hd, head: `<title>` + name + ` for homes and shops in Ocala</title><meta name=description content="` + name + `: licensed local help with clear prices, same week visits and work that is tested before we leave."><link rel=canonical href="` + path + `"><meta property="og:title" content=x><meta property="og:image" content=x><meta name="twitter:card" content=x><script type="application/ld+json">{"@type":"Service"}</script>`,
			body: `<header><a href="/">Home page</a><a href="/b">Panel upgrades</a></header><main><h1>` + name + `</h1><h2>How it works</h2>` + long(name, 20) + `</main>`}
	}
	pg["/"], pg["/b"] = mk("/", "Electrical repairs"), mk("/b", "Electrical panel upgrades")
	pg["/robots.txt"] = tp{typ: "text/plain", body: "User-agent: *\nDisallow:\nSitemap: " + base + "/s.xml"}
	pg["/s.xml"] = tp{typ: "text/xml", body: "<urlset><url><loc>" + base + "/</loc></url><url><loc>" + base + "/b</loc></url></urlset>"}
	a := audit(t, base, 100)
	for _, i := range a.Issues {
		if i.ID != "http_page" {
			t.Errorf("false alarm %s: %+v", i.ID, i.Items)
		}
	}
	if a.Pages != 2 || a.Truncated {
		t.Error("pages ", a.Pages, a.Truncated)
	}
	// Page limit: an endless site stops and says so, and no orphans are claimed.
	for i := 0; i < 60; i++ {
		pg[fmt.Sprintf("/n%d", i)] = tp{body: fmt.Sprintf(`<a href="/n%d">Next one</a>`, i+1)}
	}
	pg["/"] = tp{body: `<a href="/n0">Start here</a>`}
	a = audit(t, base, 10)
	if a.Pages != 10 || !a.Truncated || get(a, "orphan") != nil {
		t.Error("limit: ", a.Pages, a.Truncated)
	}
	// A busy server is slowed down for, never reported as broken.
	pg["/"] = tp{body: `<a href="/busy">Busy page</a>`}
	pg["/busy"] = tp{code: 429}
	n := len(*hits)
	a = audit(t, base, 10)
	if a.NotJudged != 1 || get(a, "http_4xx") != nil {
		t.Error("busy: ", a.NotJudged)
	}
	if c := strings.Count(strings.Join((*hits)[n:], "\n"), "/busy"); c != 3 {
		t.Error("retries ", c)
	}
	// Robots blocking everything, and a firewall.
	pg["/robots.txt"] = tp{typ: "text/plain", body: "User-agent: *\nDisallow: /"}
	if a = audit(t, base, 10); get(a, "robots_all") == nil || a.Score > 30 {
		t.Error("robots_all ", a.Score)
	}
	pg["/"] = tp{code: 403}
	c := &Crawler{opt: Options{Limit: 10}, update: func(string, int, int, string) {}}
	if err := c.Run(context.Background(), base+"/"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Error(err)
	}
}

func TestUnits(t *testing.T) {
	os.Unsetenv("SEODESK_ALLOW_PRIVATE")
	c := &Crawler{update: func(string, int, int, string) {}, opt: Options{Limit: 10}}
	for _, u := range []string{"http://127.0.0.1:1/", "http://192.168.1.1/"} {
		if err := c.Run(context.Background(), u); err == nil || !strings.Contains(err.Error(), "private") {
			t.Error(u, err)
		}
	}
	for _, x := range []struct {
		pat, p string
		ok     bool
	}{{"/a", "/abc", true}, {"/*.pdf$", "/x/y.pdf", true}, {"/*.pdf$", "/x.pdf?a", false}, {"/a$", "/a", true}, {"/a$", "/ab", false}, {"/*?", "/a?b", true}, {"/x*y*z", "/x1y2z3", true}} {
		if robotMatch(x.pat, x.p) != x.ok {
			t.Error(x)
		}
	}
	r := parseRobots("User-agent: Googlebot\nUser-agent: Bing\nDisallow: /g\n\nUser-agent: *\nDisallow: /\nAllow: /ok\nCrawl-delay: 2")
	g, _ := r.rulesFor("googlebot")
	s, d := r.rulesFor(botName)
	if robotsAllowed(g, "/g1") || !robotsAllowed(g, "/z") || robotsAllowed(s, "/z") || !robotsAllowed(s, "/ok/1") || d != 2 {
		t.Error("robots", g, s, d)
	}
	p := &Page{URL: "https://a.com/"}
	(&Crawler{host: "a.com"}).parsePage(p, []byte(`<html><body><img src="http://a.com/x.png" alt="">`))
	if len(p.mixed) != 1 {
		t.Error("mixed")
	}
	if cell("=1+1") != "'=1+1" {
		t.Error("csv")
	}
	if _, err := cleanInput("not a site"); err == nil {
		t.Error("input")
	}
	if countWords("It's a well-known test") != 4 {
		t.Error(countWords("It's a well-known test"))
	}
}

// Things a real WordPress blog does that are not mistakes.
func TestNormalBlogHabits(t *testing.T) {
	pg := map[string]tp{}
	_, base, _ := serve(t, pg)
	h := `<title>Recipes and ideas from our kitchen table</title><meta name=description content="Simple dinners, cakes and soups that we cook at home, tested twice and written up with clear steps.">`
	alt := strings.Repeat("long ", 25)
	side := `<aside><img src="/s.png" alt="` + alt + `"></aside>`
	pg["/s.png"] = tp{typ: "image/png", body: "x"}
	pg["/"] = tp{head: h, body: `<h1>Recipes</h1>` + side + `<a href="/page/2/">Older posts</a><a href="/story">Our story slides</a><a rel="nofollow" href="/#respond">Cancel reply</a>` + long("one", 20)}
	pg["/page/2/"] = tp{head: h, body: `<h1>Recipes</h1>` + side + long("two", 20)}
	pg["/story"] = tp{head: "<title>Five easy soups to cook this week</title>", body: `<amp-story><p>Slide</p></amp-story>`}
	a := audit(t, base, 50)
	for _, id := range []string{"title_dup", "desc_dup", "h1_dup", "int_nofollow", "h1_missing", "thin"} {
		if i := get(a, id); i != nil {
			t.Errorf("false alarm %s: %+v", id, i.Items)
		}
	}
	if i := get(a, "img_alt_long"); i == nil || i.Count != 1 || len(i.Items[0].Sources) != 2 {
		t.Errorf("long alt: %+v", i)
	}
}
