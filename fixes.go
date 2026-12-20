package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"seodesk/internal/html"
)

// Fix is one suggested change to the live website. Nothing is sent until the user presses Apply,
// and what was there before is kept so it can be put back.
type Fix struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // title, desc, alt, link, redirect, content
	Issue string `json:"issue,omitempty"`
	URL   string `json:"url"`
	Post  int    `json:"post,omitempty"`
	Name  string `json:"name,omitempty"`
	Edit  string `json:"edit,omitempty"`
	From  string `json:"from,omitempty"` // the image, link or broken address
	Old   string `json:"old"`            // what visitors see now
	New   string `json:"new"`
	Edits []Edit `json:"edits,omitempty"`
	By    string `json:"by"`
	Why   string `json:"why,omitempty"`
	State string `json:"state"` // waiting, applied, undone, failed
	Err   string `json:"err,omitempty"`
	Made  string `json:"made"`
	Done  string `json:"done,omitempty"`

	Was    string `json:"was,omitempty"`    // the saved value the change expects to find
	Before string `json:"before,omitempty"` // for undo
	After  string `json:"after,omitempty"`
	Media  int    `json:"media,omitempty"`
}

func (f Fix) public() Fix { f.Was, f.Before, f.After = "", "", ""; return f }

var fixable = map[string]string{"title_missing": "title", "title_dup": "title", "title_long": "title", "title_short": "title",
	"desc_missing": "desc", "desc_dup": "desc", "desc_long": "desc", "desc_short": "desc",
	"img_alt": "alt", "http_4xx": "redirect", "links_redirect": "link", "ext_broken": "unlink", "file_broken": "unlink"}

func (a *App) fixFile(id string) string { return filepath.Join(a.store.dir, "fixes", id+".json") }

// fixList loads the fixes of a site. The caller holds a.fixMu.
func (a *App) fixList(id string) ([]*Fix, error) {
	if !safeID.MatchString(id) {
		return nil, errors.New("site not found")
	}
	l := []*Fix{}
	b, err := os.ReadFile(a.fixFile(id))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	return l, json.Unmarshal(b, &l)
}
func (a *App) saveFixes(id string, l []*Fix) error {
	// Finished fixes are kept for undo, the newest 400.
	if len(l) > 500 {
		sort.SliceStable(l, func(i, j int) bool {
			return (l[i].State == "waiting") != (l[j].State == "waiting") && l[i].State == "waiting" || (l[i].State == "waiting") == (l[j].State == "waiting") && l[i].Made > l[j].Made
		})
		l = l[:500]
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.fixFile(id)), 0o700); err != nil {
		return err
	}
	return writeFile(a.fixFile(id), b)
}

// addFixes puts new suggestions on the list. One for the same thing takes the old one's place.
func (a *App) addFixes(id string, in []*Fix) error {
	a.fixMu.Lock()
	defer a.fixMu.Unlock()
	l, err := a.fixList(id)
	if err != nil {
		return err
	}
	key := func(f *Fix) string { return f.Kind + "|" + f.URL + "|" + f.From }
	have := map[string]bool{}
	for _, f := range in {
		f.ID, f.State, f.Made = newID(), "waiting", time.Now().Format(time.RFC3339)
		have[key(f)] = true
	}
	keep := []*Fix{}
	for _, f := range l {
		if f.State != "waiting" && f.State != "failed" || !have[key(f)] {
			keep = append(keep, f)
		}
	}
	return a.saveFixes(id, append(in, keep...))
}

type PlanIn struct {
	Issue string   `json:"issue"`
	URLs  []string `json:"urls"`
	Query string   `json:"query"`
	Skill string   `json:"skill"`
}
type Skipped struct {
	URL string `json:"url"`
	Why string `json:"why"`
}
type PlanOut struct {
	Made    int       `json:"made"`
	Skipped []Skipped `json:"skipped"`
}

func (o *PlanOut) skip(u, why string) { o.Skipped = append(o.Skipped, Skipped{u, why}) }

// plan makes suggestions for some addresses of one audit issue, or for one page to improve.
func (a *App) plan(ctx context.Context, id string, in PlanIn) (*PlanOut, error) {
	s, err := a.siteOf(id)
	if err != nil {
		return nil, err
	}
	if _, err := a.wpStatus(ctx, id); err != nil {
		return nil, err
	}
	if len(in.URLs) == 0 || len(in.URLs) > 25 {
		return nil, errors.New("choose 1 to 25 pages at a time")
	}
	for _, u := range in.URLs {
		if _, err := url.Parse(u); err != nil || len(u) > 2000 {
			return nil, errors.New("one of the addresses is not valid")
		}
	}
	o := &PlanOut{Skipped: []Skipped{}}
	var fx []*Fix
	switch k := fixable[in.Issue]; {
	case in.Issue == "improve":
		fx, err = a.planPage(ctx, s, in, o)
	case k == "title" || k == "desc":
		fx, err = a.planMeta(ctx, s, k, in, o)
	case k == "alt":
		fx, err = a.planAlt(ctx, s, in, o)
	case k == "redirect":
		fx, err = a.planRedirect(ctx, s, in, o)
	case k == "link" || k == "unlink":
		fx, err = a.planLinks(ctx, s, k, in, o)
	default:
		return nil, errors.New("this issue has no automatic fix")
	}
	if err != nil {
		return nil, err
	}
	for _, f := range fx {
		f.Issue = in.Issue
	}
	o.Made = len(fx)
	if len(fx) == 0 {
		return o, nil
	}
	return o, a.addFixes(id, fx)
}

func (a *App) lastAudit(s *Site) (*Audit, error) {
	if len(s.Audits) == 0 {
		return nil, errors.New("run an audit first")
	}
	return a.store.loadAudit(s.ID, s.Audits[0].ID)
}

// queries lists the searches a page is found for, best first.
func (a *App) queries(id, u string) []string {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	d, err := a.store.doc(id)
	if err != nil {
		return nil
	}
	p, out, seen := slug(u), []string{}, map[string]bool{}
	put := func(v any) {
		if s, _ := v.(string); s != "" && !seen[strings.ToLower(s)] && len(out) < 12 {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	str := func(r Row, k string) string { v, _ := r[k].(string); return v }
	for _, r := range d.Tabs["map"] {
		if slug(str(r, "slug")) == p {
			put(r["keyword"])
		}
	}
	for _, r := range d.Tabs["gscq"] {
		if x := str(r, "page"); x != "" && slug(x) == p {
			put(r["query"])
		}
	}
	for _, r := range d.Tabs["keywords"] {
		if x := str(r, "page"); x != "" && slug(x) == p {
			put(r["keyword"])
		}
	}
	return out
}

// slug compares addresses as plain paths, like path() in the interface.
func slug(s string) string {
	if u, err := url.Parse(s); err == nil {
		s = u.Path
	}
	return "/" + strings.ToLower(strings.Trim(s, "/"))
}

func (a *App) aiName() string {
	if p, _, err := a.currentAI(); err == nil {
		return p.Name
	}
	return "Rule"
}

func (a *App) planMeta(ctx context.Context, s *Site, kind string, in PlanIn, o *PlanOut) ([]*Fix, error) {
	pages, err := a.wpPages(ctx, s.ID, in.URLs)
	if err != nil {
		return nil, err
	}
	type job struct {
		f *Fix
		t string
	}
	var jobs []job
	for _, u := range in.URLs {
		p, ok := pages[u]
		if !ok {
			o.skip(u, "This is not a post or page, so change it in your SEO plugin")
			continue
		}
		art, err := readArticle(ctx, u)
		if err != nil {
			o.skip(u, cap1(err.Error()))
			continue
		}
		f := &Fix{Kind: kind, URL: u, Post: p.ID, Name: p.Title, Edit: p.Edit, By: a.aiName(), Old: art.Title, Was: p.SEO}
		if kind == "desc" {
			f.Old, f.Was = art.Desc, p.Desc
		}
		jobs = append(jobs, job{f, fmt.Sprintf("Title now: %s\nDescription now: %s\nMain heading: %s\nSearches it is found for: %s\nText: %s", art.Title, art.Desc, art.H1, strings.Join(a.queries(s.ID, u), ", "), trunc(art.Text, 1800))})
	}
	if len(jobs) == 0 {
		return nil, nil
	}
	rule, lo, hi := "a page title for Google: 35 to 60 characters, the main search near the front, specific to this page, different for every page, without the website name", 15, 65
	if kind == "desc" {
		rule, lo, hi = "a meta description: 110 to 155 characters, says what the reader gets on this page, one or two plain sentences, different for every page", 70, 165
	}
	ask := func(l []job, extra string) error {
		var b strings.Builder
		fmt.Fprintf(&b, "Write %s.%s\nAnswer as [{\"n\":1,\"text\":\"...\"}].\n", rule, extra)
		for i, j := range l {
			fmt.Fprintf(&b, "\n<page n=\"%d\" address=\"%s\">\n%s\n</page>\n", i+1, j.f.URL, strings.ReplaceAll(j.t, "</page>", ""))
		}
		var r []struct {
			N    int    `json:"n"`
			Text string `json:"text"`
		}
		if err := a.askJSON(ctx, aiRules, b.String(), nil, &r); err != nil {
			return err
		}
		for _, x := range r {
			t := clean(strings.Trim(tagRE.ReplaceAllString(x.Text, ""), `"`))
			if n := utf8.RuneCountInString(t); x.N >= 1 && x.N <= len(l) && n >= lo && n <= hi && t != l[x.N-1].f.Old {
				l[x.N-1].f.New = t
			}
		}
		return nil
	}
	if err := ask(jobs, ""); err != nil {
		return nil, err
	}
	var again []job
	for _, j := range jobs {
		if j.f.New == "" {
			again = append(again, j)
		}
	}
	if len(again) > 0 {
		ask(again, fmt.Sprintf(" The last try had the wrong length. Count the characters: at least %d and at most %d.", lo, hi-5))
	}
	var out []*Fix
	for _, j := range jobs {
		if j.f.New == "" {
			o.skip(j.f.URL, "The AI gave no text of the right length. Try again")
		} else {
			out = append(out, j.f)
		}
	}
	return out, nil
}
func cap1(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// bareImages finds images of a page that have no alt text at all.
func bareImages(src, page string) []string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil
	}
	base, _ := url.Parse(page)
	out, seen := []string{}, map[string]bool{}
	var w func(*html.Node)
	w = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "noscript" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "img" {
			if _, ok := attr(n, "alt"); !ok {
				v := av(n, "src")
				for _, k := range []string{"data-lazy-src", "data-src"} {
					if strings.HasPrefix(v, "data:") || v == "" {
						v = av(n, k)
					}
				}
				if x, err := base.Parse(v); err == nil && v != "" && strings.HasPrefix(x.Scheme, "http") && !seen[x.String()] {
					seen[x.String()] = true
					out = append(out, x.String())
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			w(c)
		}
	}
	w(doc)
	return out
}

func (a *App) planAlt(ctx context.Context, s *Site, in PlanIn, o *PlanOut) ([]*Fix, error) {
	if _, _, err := a.currentAI(); err != nil {
		return nil, err
	}
	pages, err := a.wpPages(ctx, s.ID, in.URLs)
	if err != nil {
		return nil, err
	}
	var out []*Fix
	c := &Crawler{client: newClient()}
	for _, u := range in.URLs {
		p, ok := pages[u]
		if !ok {
			o.skip(u, "This is not a post or page")
			continue
		}
		f, final := c.getFollow(ctx, u, maxBody)
		if f.err != nil || f.status != 200 {
			o.skip(u, "The page could not be opened")
			continue
		}
		art, _ := parseArticle(string(f.body), final)
		text := ""
		if art != nil {
			text = trunc(art.Text, 900)
		}
		l := bareImages(string(f.body), final)
		if len(l) == 0 {
			o.skip(u, "Every image has alt text now")
		}
		l = l[:min(len(l), 12)]
		for len(l) > 0 {
			k := l[:min(4, len(l))]
			l = l[len(k):]
			var pics []Picture
			b := fmt.Sprintf("Write alt text for each image: what it shows, for someone who cannot see it, 4 to 16 words, no \"image of\". If an image is missing below, use its file name. If you cannot tell, answer with an empty text.\nAnswer as [{\"n\":1,\"text\":\"...\"}].\n<page>\n%s\n%s\n</page>\n", p.Title, text)
			for i, src := range k {
				note := "no picture, only the file name"
				if g := c.get(ctx, "GET", src, 4<<20); g.err == nil && g.status == 200 && len(g.body) < 4<<20 {
					if t := http.DetectContentType(g.body); t == "image/jpeg" || t == "image/png" || t == "image/webp" || t == "image/gif" {
						pics = append(pics, Picture{t, g.body})
						note = fmt.Sprintf("picture %d", len(pics))
					}
				}
				b += fmt.Sprintf("%d: %s (%s)\n", i+1, path.Base(src), note)
			}
			var r []struct {
				N    int    `json:"n"`
				Text string `json:"text"`
			}
			if err := a.askJSON(ctx, aiRules, b, pics, &r); err != nil {
				return out, err
			}
			for _, x := range r {
				if t := clean(tagRE.ReplaceAllString(x.Text, "")); x.N >= 1 && x.N <= len(k) && t != "" && utf8.RuneCountInString(t) <= 160 {
					out = append(out, &Fix{Kind: "alt", URL: u, Post: p.ID, Name: p.Title, Edit: p.Edit, From: k[x.N-1], New: t, By: a.aiName()})
				}
			}
		}
	}
	return out, nil
}

var slugWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

func slugWords(u string) map[string]bool {
	m := map[string]bool{}
	p, _ := url.PathUnescape(pathOf(u))
	for _, w := range slugWord.FindAllString(strings.ToLower(p), -1) {
		if len(w) > 2 && w != "the" && w != "and" && w != "for" && w != "with" && w != "blog" && w != "category" && w != "page" {
			m[strings.TrimSuffix(w, "s")] = true
		}
	}
	return m
}

// nearest ranks live pages by how many words their address shares with a broken one.
func nearest(u string, live []*Page) (best []*Page, top float64) {
	want := slugWords(u)
	type sc struct {
		p *Page
		s float64
	}
	var l []sc
	for _, p := range live {
		h, n := slugWords(p.URL), 0
		for w := range want {
			if h[w] {
				n++
			}
		}
		if n > 0 {
			l = append(l, sc{p, float64(2*n) / float64(len(want)+len(h))})
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].s > l[j].s })
	for i, x := range l {
		if i == 0 {
			top = x.s
		}
		if i < 10 {
			best = append(best, x.p)
		}
	}
	return
}

func (a *App) planRedirect(ctx context.Context, s *Site, in PlanIn, o *PlanOut) ([]*Fix, error) {
	au, err := a.lastAudit(s)
	if err != nil {
		return nil, err
	}
	var live []*Page
	for _, p := range au.PageList {
		if p.Indexable() && p.Redirect == "" && !regexp.MustCompile(`/page/\d+/?$`).MatchString(p.URL) {
			live = append(live, p)
		}
	}
	_, _, noAI := a.currentAI()
	type job struct {
		u    string
		c    []*Page
		pick *Page
	}
	var jobs []*job
	for _, u := range in.URLs {
		if !sameSite(u, s.URL) || slug(u) == "/" {
			o.skip(u, "This address is not on your website")
			continue
		}
		c, top := nearest(u, live)
		if len(c) == 0 {
			o.skip(u, "No similar page exists. Write it again, or remove the links to it")
			continue
		}
		j := &job{u: u, c: c}
		if noAI != nil || top > 0.99 {
			if top >= 0.6 {
				j.pick = c[0]
			} else {
				o.skip(u, "No page is close enough. Connect an AI to compare the topics")
				continue
			}
		}
		jobs = append(jobs, j)
	}
	var open []*job
	b := "These pages are gone. For each, choose the live page that serves the same reader need, or 0 when none truly does.\nAnswer as [{\"n\":1,\"pick\":2}].\n"
	for _, j := range jobs {
		if j.pick == nil {
			open = append(open, j)
			b += fmt.Sprintf("\n<page n=\"%d\" gone=\"%s\">\n", len(open), pathOf(j.u))
			for i, p := range j.c {
				b += fmt.Sprintf("%d: %s | %s\n", i+1, pathOf(p.URL), trunc(p.Title(), 90))
			}
			b += "</page>\n"
		}
	}
	if len(open) > 0 {
		var r []struct {
			N    int `json:"n"`
			Pick int `json:"pick"`
		}
		if err := a.askJSON(ctx, aiRules, b, nil, &r); err != nil {
			return nil, err
		}
		for _, x := range r {
			if x.N >= 1 && x.N <= len(open) && x.Pick >= 1 && x.Pick <= len(open[x.N-1].c) {
				open[x.N-1].pick = open[x.N-1].c[x.Pick-1]
			}
		}
	}
	var out []*Fix
	for _, j := range jobs {
		if j.pick == nil {
			o.skip(j.u, "No live page covers the same topic. Write it again, or remove the links to it")
			continue
		}
		by := "Rule"
		for _, x := range open {
			if x == j {
				by = a.aiName()
			}
		}
		out = append(out, &Fix{Kind: "redirect", URL: j.u, From: j.u, Old: "Page not found", New: j.pick.URL, Name: j.pick.Title(), By: by})
	}
	return out, nil
}

func (a *App) planLinks(ctx context.Context, s *Site, kind string, in PlanIn, o *PlanOut) ([]*Fix, error) {
	au, err := a.lastAudit(s)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, u := range in.URLs {
		want[u] = true
	}
	type pair struct {
		URL  string `json:"url"`
		From string `json:"from"`
		to   string
	}
	var l []pair
	for _, i := range au.Issues {
		if i.ID != in.Issue {
			continue
		}
		for _, t := range i.Items {
			if !want[t.URL] {
				continue
			}
			to := ""
			if kind == "link" {
				if to = strings.TrimPrefix(t.Detail, "Goes to "); !strings.HasPrefix(to, "http") {
					continue
				}
			}
			for _, src := range t.Sources {
				l = append(l, pair{src, t.URL, to})
			}
		}
	}
	if len(l) > 300 {
		l = l[:300]
	}
	if len(l) == 0 {
		o.skip(in.URLs[0], "The audit did not save where this link is")
		return nil, nil
	}
	var r []struct {
		ID    int    `json:"id"`
		Count int    `json:"count"`
		Text  string `json:"text"`
		Title string `json:"title"`
	}
	if err := a.wp(ctx, s.ID, "POST", "/seo-desk/v1/links", map[string]any{"pairs": l}, &r); err != nil {
		return nil, err
	}
	var out []*Fix
	found := map[string]bool{}
	for i, x := range r {
		if i < len(l) && x.Count > 0 {
			found[l[i].From] = true
			w := "The link already ends up there, after a detour"
			if kind == "unlink" {
				w = "The page it points to is gone. The words stay, only the link goes"
			}
			out = append(out, &Fix{Kind: "link", URL: l[i].URL, Post: x.ID, Name: x.Title, From: l[i].From, Old: l[i].From, New: l[i].to, Why: w + ". Link text: " + trunc(x.Text, 80), By: "Rule"})
		}
	}
	for _, u := range in.URLs {
		if !found[u] {
			o.skip(u, "The link is in a menu, widget or page builder, not in an article")
		}
	}
	return out, nil
}

// planPage suggests edits for one page that already ranks, for one search.
func (a *App) planPage(ctx context.Context, s *Site, in PlanIn, o *PlanOut) ([]*Fix, error) {
	u := in.URLs[0]
	if !sameSite(u, s.URL) {
		return nil, errors.New("that page is not on this website")
	}
	if _, _, err := a.currentAI(); err != nil {
		return nil, err
	}
	pages, err := a.wpPages(ctx, s.ID, []string{u})
	if err != nil {
		return nil, err
	}
	p, ok := pages[u]
	if !ok {
		return nil, errors.New("WordPress has no post or page at that address")
	}
	if p.Builder {
		return nil, errors.New("this page is made with a page builder, so its text can only be edited there")
	}
	seg := segments(p.Content)
	if len(seg) < 3 {
		return nil, errors.New("this page has too little plain text to edit")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Today is %s. This page is already shown on Google. Improve it for the search %q.\n", time.Now().Format("2 January 2006"), in.Query)
	if q := a.queries(s.ID, u); len(q) > 0 {
		fmt.Fprintf(&b, "Other searches it is found for: %s.\n", strings.Join(q, ", "))
	}
	b.WriteString(a.briefFor(s.ID, u))
	if in.Skill != "" {
		fmt.Fprintf(&b, "The owner's writing rules:\n%s\n", trunc(in.Skill, 6000))
	}
	b.WriteString(`Suggest 3 to 10 edits that matter most: answer the search in the opening lines, remove repeated keyword phrases, fix dates or seasons that are out of date, clear up vague claims, and add a short FAQ only for questions the text can answer.
Do not add facts that are not in the text. Where a fact from the owner would help, do not invent it.
Each numbered line is one paragraph or heading. "replace" rewrites that one line and must keep every link in it exactly. "after" adds new text behind it, with ## for headings and - for lists.
Answer as [{"n":3,"do":"replace","text":"...","why":"a short reason"}].
<page>
`)
	for i, x := range seg {
		t := fmt.Sprintf("%d [%s] %s\n", i+1, x.Tag, strings.ReplaceAll(x.Text, "</page>", ""))
		if b.Len()+len(t) > 60000 {
			break
		}
		b.WriteString(t)
	}
	b.WriteString("</page>")
	var ed []Edit
	if err := a.askJSON(ctx, aiRules, b.String(), nil, &ed); err != nil {
		return nil, err
	}
	var out []*Fix
	if ed = checkEdits(p.Content, ed); len(ed) > 0 {
		out = append(out, &Fix{Kind: "content", URL: u, Post: p.ID, Name: p.Title, Edit: p.Edit, Edits: ed, Was: p.Hash, By: a.aiName(), Why: "For the search: " + in.Query})
	} else {
		o.skip(u, "The AI found nothing safe to change in the text")
	}
	for _, k := range []string{"title", "desc"} {
		f, err := a.planMeta(ctx, s, k, PlanIn{URLs: []string{u}}, o)
		if err != nil {
			return out, err
		}
		out = append(out, f...)
	}
	return out, nil
}

func (a *App) briefFor(id, u string) string {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	d, err := a.store.doc(id)
	if err != nil {
		return ""
	}
	for _, r := range d.Tabs["briefs"] {
		if v, _ := r["slug"].(string); slug(v) == slug(u) {
			t := ""
			for _, k := range [][2]string{{"job", "What the reader needs"}, {"cover", "Must cover"}, {"facts", "Facts and sources"}, {"experience", "First-hand proof"}} {
				if x, _ := r[k[0]].(string); x != "" {
					t += k[1] + ": " + x + "\n"
				}
			}
			if t != "" {
				return "The owner's brief:\n" + t
			}
		}
	}
	return ""
}

// suggest takes ideas from Claude over the direct connection. They wait for the user like any other.
func (a *App) suggest(ctx context.Context, id string, in []Fix) (*PlanOut, error) {
	s, err := a.siteOf(id)
	if err != nil {
		return nil, err
	}
	if len(in) == 0 || len(in) > 25 {
		return nil, errors.New("send 1 to 25 suggestions at a time")
	}
	urls := []string{}
	for _, f := range in {
		if !sameSite(f.URL, s.URL) {
			return nil, fmt.Errorf("%s is not on this website", f.URL)
		}
		urls = append(urls, f.URL)
	}
	pages, err := a.wpPages(ctx, id, urls)
	if err != nil {
		return nil, err
	}
	o := &PlanOut{Skipped: []Skipped{}}
	var out []*Fix
	for _, f := range in {
		n := &Fix{Kind: f.Kind, URL: f.URL, From: f.From, New: clean(tagRE.ReplaceAllString(f.New, "")), Why: trunc(f.Why, 300), By: "Claude"}
		if f.Kind == "redirect" {
			if !sameSite(n.New, s.URL) || slug(n.New) == slug(f.URL) {
				o.skip(f.URL, "a redirect must go to another page on this website")
				continue
			}
			n.From, n.Old = f.URL, "Page not found"
			out = append(out, n)
			continue
		}
		p, ok := pages[f.URL]
		if !ok {
			o.skip(f.URL, "no post or page at this address")
			continue
		}
		n.Post, n.Name, n.Edit = p.ID, p.Title, p.Edit
		switch f.Kind {
		case "title", "desc":
			lim := 70
			n.Was = p.SEO
			if f.Kind == "desc" {
				lim, n.Was = 170, p.Desc
			}
			if n.New == "" || utf8.RuneCountInString(n.New) > lim {
				o.skip(f.URL, fmt.Sprintf("the text must have 1 to %d characters", lim))
				continue
			}
			if art, err := readArticle(ctx, f.URL); err == nil {
				n.Old = art.Title
				if f.Kind == "desc" {
					n.Old = art.Desc
				}
			}
		case "alt":
			if n.New == "" || f.From == "" {
				o.skip(f.URL, "give the image address in from and the alt text in new")
				continue
			}
		case "link":
			n.Old = f.From
			if n.New != "" && !strings.HasPrefix(n.New, "http") {
				o.skip(f.URL, "the new link must be a full address")
				continue
			}
		case "content":
			if p.Builder {
				o.skip(f.URL, "this page is made with a page builder")
				continue
			}
			if n.Edits = checkEdits(p.Content, f.Edits); len(n.Edits) == 0 {
				o.skip(f.URL, "no edit could be used. Read the numbered text again and keep every link")
				continue
			}
			n.New, n.Was = "", p.Hash
		default:
			o.skip(f.URL, "unknown kind")
			continue
		}
		out = append(out, n)
	}
	o.Made = len(out)
	if len(out) == 0 {
		return o, nil
	}
	return o, a.addFixes(id, out)
}

func (f *Fix) send(ctx context.Context, a *App, id string) error {
	v := map[string]any{"kind": f.Kind, "id": f.Post, "value": f.New, "old": f.Was, "from": f.From}
	if f.Kind == "content" {
		pages, err := a.wpPages(ctx, id, []string{f.URL})
		if err != nil {
			return err
		}
		p := pages[f.URL]
		if p.Hash != f.Was {
			return errors.New("this page was edited since. Ask for a new suggestion")
		}
		n, err := applyEdits(p.Content, f.Edits)
		if err != nil {
			return err
		}
		v["value"] = n
	}
	r, err := a.wpApply(ctx, id, v)
	if err != nil {
		return err
	}
	f.Before, f.After, f.Media = r.Before, r.Hash, r.Media
	if f.Kind == "title" || f.Kind == "desc" {
		f.After = r.After
	}
	if f.Kind == "redirect" {
		f.After = f.New
	}
	return nil
}

// back puts the old value in place again, unless someone changed it in the meantime.
func (f *Fix) back(ctx context.Context, a *App, id string) error {
	v := map[string]any{"kind": f.Kind, "id": f.Post, "value": f.Before, "old": f.After, "from": f.From}
	if f.Kind == "link" || f.Kind == "alt" {
		v["kind"] = "content"
	}
	if f.Kind != "alt" || f.After != "" {
		if _, err := a.wpApply(ctx, id, v); err != nil {
			return err
		}
	}
	if f.Media > 0 {
		_, err := a.wpApply(ctx, id, map[string]any{"kind": "media", "id": f.Media, "value": "", "old": f.New})
		return err
	}
	return nil
}

// act applies or undoes fixes one by one, and saves after each so nothing is forgotten.
func (a *App) act(ctx context.Context, id, what string, ids []string) ([]Fix, error) {
	if len(ids) > 50 {
		return nil, errors.New("choose up to 50 at a time")
	}
	a.fixMu.Lock()
	defer a.fixMu.Unlock()
	l, err := a.fixList(id)
	if err != nil {
		return nil, err
	}
	out, done := []Fix{}, map[string]int{}
	if what == "undo" { // the newest change to a page has to go first
		sort.SliceStable(ids, func(i, j int) bool { return doneAt(l, ids[i]) > doneAt(l, ids[j]) })
	}
	for _, x := range ids {
		for i, f := range l {
			if f.ID != x {
				continue
			}
			switch {
			case what == "skip" && f.State != "applied":
				l = append(l[:i:i], l[i+1:]...)
			case what == "apply" && (f.State == "waiting" || f.State == "failed" || f.State == "undone"):
				was := f.State
				if err := f.send(ctx, a, id); err != nil {
					f.Err = cap1(err.Error())
					if was != "undone" {
						f.State = "failed"
					}
				} else {
					f.State, f.Err, f.Done = "applied", "", time.Now().Format(time.RFC3339Nano)
					done[f.Kind]++
				}
			case what == "undo" && f.State == "applied":
				if err := f.back(ctx, a, id); err != nil {
					f.Err = cap1(err.Error())
				} else {
					f.State, f.Err, f.Done = "undone", "", time.Now().Format(time.RFC3339Nano)
				}
			}
			out = append(out, f.public())
			if err := a.saveFixes(id, l); err != nil {
				return out, err
			}
			break
		}
	}
	if len(done) > 0 {
		names := map[string]string{"title": "page titles", "desc": "meta descriptions", "alt": "image descriptions", "link": "links", "redirect": "redirects", "content": "article edits"}
		p := []string{}
		for _, k := range []string{"title", "desc", "alt", "link", "redirect", "content"} {
			if done[k] > 0 {
				p = append(p, fmt.Sprintf("%d %s", done[k], names[k]))
			}
		}
		a.store.change(id, []Op{{Op: "add", Tab: "ailog", Row: Row{"id": newID(), "date": time.Now().Format("2006-01-02"), "who": a.store.settings().Name, "goal": "Apply approved fixes", "done": "Sent to the website: " + strings.Join(p, ", "), "impact": "Clicks and position of these pages", "check": time.Now().AddDate(0, 0, 28).Format("2006-01-02")}}})
	}
	return out, nil
}
func doneAt(l []*Fix, id string) string {
	for _, f := range l {
		if f.ID == id {
			return f.Done
		}
	}
	return ""
}

// editFix changes the suggested text, or ticks edits on and off, before it is applied.
func (a *App) editFix(id, fix, text string, off []int) (Fix, error) {
	a.fixMu.Lock()
	defer a.fixMu.Unlock()
	l, err := a.fixList(id)
	if err != nil {
		return Fix{}, err
	}
	for _, f := range l {
		if f.ID != fix {
			continue
		}
		if f.State == "applied" {
			return Fix{}, errors.New("this fix is already on the website. Undo it first")
		}
		if f.Kind == "content" {
			m := map[int]bool{}
			for _, i := range off {
				m[i] = true
			}
			for i := range f.Edits {
				f.Edits[i].Off = m[i]
			}
		} else {
			t := clean(text)
			if t == "" && f.Kind != "link" {
				return Fix{}, errors.New("write a text first")
			}
			s, err := a.siteOf(id)
			if err != nil {
				return Fix{}, err
			}
			if f.Kind == "redirect" && !sameSite(t, s.URL) {
				return Fix{}, errors.New("a redirect may only go to a page on this website")
			}
			f.New = t
		}
		return f.public(), a.saveFixes(id, l)
	}
	return Fix{}, errors.New("that suggestion is gone")
}
