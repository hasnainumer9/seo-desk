package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const botName = "MetaTagSEODesk"
const userAgent = "Mozilla/5.0 (compatible; " + botName + "/" + version + ")"
const maxBody = 6 << 20

type Options struct {
	Limit    int  `json:"limit"`
	Outgoing bool `json:"outgoing"`
	Images   bool `json:"images"`
	Speed    bool `json:"speed"`
}

type Progress struct {
	Running bool   `json:"running"`
	Phase   string `json:"phase"`
	Done    int    `json:"done"`
	Found   int    `json:"found"`
	Limit   int    `json:"limit"`
	Current string `json:"current"`
	Error   string `json:"error,omitempty"`
	AuditID string `json:"auditId,omitempty"`
}

// Resource is an outgoing link, linked file or image we only checked, not crawled.
type Resource struct {
	URL     string   `json:"url"`
	Status  int      `json:"status"`
	State   string   `json:"state"` // ok, broken, unsure
	Note    string   `json:"note,omitempty"`
	Bytes   int64    `json:"bytes"`
	Pages   []string `json:"pages"`
	Count   int      `json:"count"`
	Alt     string   `json:"alt,omitempty"`
	NoAlt   bool     `json:"noAlt,omitempty"`
	NonSite bool     `json:"external,omitempty"`
}

type Crawler struct {
	opt      Options
	start    string
	host     string
	client   *http.Client
	robots   *Robots
	myRules  []robotRule
	gRules   []robotRule
	robotsSt int
	sitemap  map[string]bool
	smFiles  []string
	pages    map[string]*Page
	order    []string
	blocked  map[string]bool
	queued   map[string]bool
	files    map[string]bool
	outgoing []*Resource
	imgs     []*Resource
	fileRes  []*Resource
	trunc    bool
	stopped  bool
	speed    []Speed
	speedKey string
	httpNote string // "" = redirects to https, else problem
	update   func(phase string, done, found int, cur string)

	mu       sync.Mutex
	nextSlot time.Time
	interval time.Duration
}

var errPrivate = errors.New("that address is on a private network, so it was not opened")

func newClient() *http.Client {
	allowPrivate := os.Getenv("SEODESK_ALLOW_PRIVATE") == "1"
	d := &net.Dialer{Timeout: 12 * time.Second}
	tr := &http.Transport{MaxIdleConnsPerHost: 8, TLSHandshakeTimeout: 12 * time.Second,
		ResponseHeaderTimeout: 25 * time.Second, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true}
	if os.Getenv("SEODESK_USE_PROXY") == "1" {
		tr.Proxy = http.ProxyFromEnvironment
	} else {
		d.Control = func(_, addr string, _ syscall.RawConn) error {
			h, _, _ := net.SplitHostPort(addr)
			ip := net.ParseIP(h)
			if !allowPrivate && (ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()) {
				return errPrivate
			}
			return nil
		}
	}
	tr.DialContext = d.DialContext
	return &http.Client{Transport: tr, Timeout: 45 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func normURL(u *url.URL) string {
	v := *u
	v.Fragment, v.RawFragment, v.User = "", "", nil
	v.Scheme = strings.ToLower(v.Scheme)
	v.Host = strings.ToLower(v.Host)
	if (v.Scheme == "http" && v.Port() == "80") || (v.Scheme == "https" && v.Port() == "443") {
		v.Host = v.Hostname()
	}
	if v.Path == "" {
		v.Path = "/"
	}
	v.ForceQuery = false
	return v.String()
}

func bareHost(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.")
}
func (c *Crawler) internal(u string) bool { return bareHost(u) == c.host }

func pathOf(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return "/"
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

var fileExt = regexp.MustCompile(`(?i)^\.(pdf|docx?|xlsx?|pptx?|zip|rar|7z|gz|exe|dmg|apk|jpe?g|png|gif|webp|avif|svg|ico|bmp|mp3|mp4|webm|mov|avi|wav|css|js|json|xml|rss|txt|csv|woff2?|ttf|ics|epub)$`)

func isFile(s string) bool {
	u, err := url.Parse(s)
	return err == nil && fileExt.MatchString(path.Ext(u.Path))
}

// Links that do something when opened, so a crawler must never follow them.
var unsafeLink = regexp.MustCompile(`(?i)(add-to-cart=|add_to_cart|remove_item=|add_to_wishlist|logout|signout|sign-out|log-out|[?&]action=|wp-login|/wp-admin|replytocom=|_wpnonce=|[?&]delete|unsubscribe)`)

func (c *Crawler) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	if c.nextSlot.Before(now) {
		c.nextSlot = now
	}
	d := c.nextSlot.Sub(now)
	c.nextSlot = c.nextSlot.Add(c.interval)
	c.mu.Unlock()
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (c *Crawler) slowDown() {
	c.mu.Lock()
	c.interval = min(max(c.interval*2, time.Second), 5*time.Second)
	if t := time.Now().Add(5 * time.Second); c.nextSlot.Before(t) {
		c.nextSlot = t
	}
	c.mu.Unlock()
}

type fetched struct {
	status int
	header http.Header
	body   []byte
	ttfb   time.Duration
	err    error
}

func (c *Crawler) get(ctx context.Context, method, u string, limit int64) fetched {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return fetched{err: err}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en")
	var wrote, first time.Time
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest:         func(httptrace.WroteRequestInfo) { wrote = time.Now() },
		GotFirstResponseByte: func() { first = time.Now() }}))
	res, err := c.client.Do(req)
	if err != nil {
		return fetched{err: err}
	}
	defer res.Body.Close()
	f := fetched{status: res.StatusCode, header: res.Header, ttfb: first.Sub(wrote)}
	f.body, f.err = io.ReadAll(io.LimitReader(res.Body, limit))
	return f
}

func (c *Crawler) getFollow(ctx context.Context, u string, limit int64) (fetched, string) {
	var f fetched
	for i := 0; i < 8; i++ {
		f = c.get(ctx, "GET", u, limit)
		if f.err != nil || f.status < 300 || f.status > 399 || f.header.Get("Location") == "" {
			return f, u
		}
		b, _ := url.Parse(u)
		n, err := b.Parse(f.header.Get("Location"))
		if err != nil {
			return f, u
		}
		u = normURL(n)
	}
	f.err = errors.New("redirects in a loop")
	return f, u
}

func errText(err error) string {
	var dns *net.DNSError
	var ne net.Error
	s := err.Error()
	switch {
	case errors.Is(err, errPrivate):
		return errPrivate.Error()
	case errors.As(err, &dns) && dns.IsNotFound:
		return "domain not found"
	case errors.As(err, &ne) && ne.Timeout():
		return "timed out"
	case strings.Contains(s, "certificate"), strings.Contains(s, "x509"):
		return "security certificate problem"
	case strings.Contains(s, "refused"):
		return "connection refused"
	case strings.Contains(s, "loop"):
		return "redirects in a loop"
	}
	return "connection failed"
}

// cleanInput turns what a person types into a URL without a scheme guess.
func cleanInput(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		(!strings.Contains(u.Hostname(), ".") && u.Hostname() != "localhost") {
		return "", errors.New("that does not look like a website address")
	}
	return normURL(u), nil
}

func (c *Crawler) Run(ctx context.Context, input string) error {
	c.client = newClient()
	defer c.client.CloseIdleConnections()
	c.interval = 120 * time.Millisecond
	c.sitemap, c.pages, c.blocked = map[string]bool{}, map[string]*Page{}, map[string]bool{}
	c.queued, c.files = map[string]bool{}, map[string]bool{}
	c.update("Opening the home page", 0, 0, input)

	f, final := c.getFollow(ctx, input, maxBody)
	if f.err != nil && strings.HasPrefix(input, "https://") && ctx.Err() == nil {
		if f2, u2 := c.getFollow(ctx, "http://"+strings.TrimPrefix(input, "https://"), maxBody); f2.err == nil {
			f, final = f2, u2
		}
	}
	if ctx.Err() != nil {
		return errors.New("stopped before any page was read")
	}
	if f.err != nil {
		return fmt.Errorf("could not open the site: %s", errText(f.err))
	}
	switch {
	case f.status == 401 || f.status == 403 || f.status == 429 || (f.status == 503 && f.header.Get("cf-mitigated") != ""):
		return fmt.Errorf("the site refused the crawler (code %d). Its firewall or bot protection is likely blocking it. Allow the user agent %q in the firewall, then run it again", f.status, botName)
	case f.status >= 400:
		return fmt.Errorf("the home page answered with code %d, so there was nothing to crawl", f.status)
	}
	c.start, c.host = final, bareHost(final)
	root, _ := url.Parse(final)
	origin := root.Scheme + "://" + root.Host

	// Is plain http sent to https?
	if root.Scheme == "https" {
		if h := c.get(ctx, "GET", "http://"+root.Host+"/", 1024); h.err == nil && h.status < 300 {
			c.httpNote = "http://" + root.Host + "/"
		}
	}
	c.update("Reading robots.txt and sitemaps", 0, 0, origin+"/robots.txt")
	rf, _ := c.getFollow(ctx, origin+"/robots.txt", 1<<20)
	c.robots = &Robots{}
	if rf.err == nil {
		c.robotsSt = rf.status
		if rf.status == 200 {
			if strings.Contains(strings.ToLower(rf.header.Get("Content-Type")), "html") {
				c.robotsSt = 404 // a soft 404 page
			} else {
				c.robots = parseRobots(string(rf.body))
			}
		}
	}
	var delay float64
	c.myRules, delay = c.robots.rulesFor(botName)
	c.gRules, _ = c.robots.rulesFor("googlebot")
	if delay > 0 {
		c.interval = max(c.interval, time.Duration(min(delay, 10)*float64(time.Second)))
	}
	c.readSitemaps(ctx, origin)
	c.crawl(ctx)
	if ctx.Err() == nil {
		c.checkResources(ctx)
	}
	if ctx.Err() == nil && c.opt.Speed {
		r, _ := http.NewRequestWithContext(ctx, "GET", c.start, nil)
		c.speedTest(r, c.speedKey)
	}
	c.stopped = ctx.Err() != nil
	if len(c.pages) == 0 {
		return errors.New("stopped before any page was read")
	}
	return nil
}

func (c *Crawler) readSitemaps(ctx context.Context, origin string) {
	todo := append([]string{}, c.robots.Sitemaps...)
	guess := len(todo) == 0
	if guess {
		todo = []string{origin + "/sitemap.xml", origin + "/sitemap_index.xml", origin + "/wp-sitemap.xml"}
	}
	seen := map[string]bool{}
	for i := 0; i < len(todo) && i < 60 && len(c.sitemap) < 50000 && ctx.Err() == nil; i++ {
		u := todo[i]
		if seen[u] || (guess && len(c.smFiles) > 0 && i < 3) {
			continue
		}
		seen[u] = true
		if c.wait(ctx) != nil {
			return
		}
		c.update("Reading robots.txt and sitemaps", 0, len(c.sitemap), u)
		f, _ := c.getFollow(ctx, u, 50<<20)
		if f.err != nil || f.status != 200 {
			continue
		}
		b := f.body
		if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
			if z, err := gzip.NewReader(bytes.NewReader(b)); err == nil {
				b, _ = io.ReadAll(io.LimitReader(z, 50<<20))
			}
		}
		dec := xml.NewDecoder(bytes.NewReader(b))
		dec.Strict = false
		dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		kind, parent := "", ""
		for {
			t, err := dec.Token()
			if err != nil {
				break
			}
			e, ok := t.(xml.StartElement)
			if !ok {
				continue
			}
			switch e.Name.Local {
			case "urlset", "sitemapindex":
				kind = e.Name.Local
				c.smFiles = append(c.smFiles, u)
			case "url", "sitemap":
				parent = e.Name.Local
			case "loc":
				if strings.Contains(e.Name.Space, "image") || strings.Contains(e.Name.Space, "video") {
					continue
				}
				var s string
				if dec.DecodeElement(&s, &e) != nil {
					continue
				}
				p, err := url.Parse(strings.TrimSpace(s))
				if err != nil || p.Host == "" {
					continue
				}
				if kind == "sitemapindex" && parent == "sitemap" {
					todo = append(todo, p.String())
				} else if n := normURL(p); kind == "urlset" && c.internal(n) {
					c.sitemap[n] = true
				}
			}
		}
	}
}

func (c *Crawler) crawl(ctx context.Context) {
	type result struct {
		u     string
		p     *Page
		retry bool
	}
	var queue []string
	add := func(u string) {
		if c.queued[u] || !c.internal(u) || unsafeLink.MatchString(u) {
			return
		}
		if isFile(u) {
			c.files[u] = true
			return
		}
		c.queued[u] = true
		if !robotsAllowed(c.myRules, pathOf(u)) && u != c.start {
			c.blocked[u] = true
			return
		}
		queue = append(queue, u)
	}
	add(c.start)
	results := make(chan result)
	tries := map[string]int{}
	inflight, count, total := 0, 0, 0
	smAdded := false
	for {
		for ctx.Err() == nil && inflight < 5 && len(queue) > 0 && count+inflight < c.opt.Limit && total < c.opt.Limit*3 {
			u := queue[0]
			queue = queue[1:]
			inflight++
			total++
			go func() {
				if c.wait(ctx) != nil {
					results <- result{u: u}
					return
				}
				p, retry := c.fetchPage(ctx, u)
				results <- result{u, p, retry}
			}()
		}
		if inflight == 0 {
			if !smAdded && ctx.Err() == nil && count < c.opt.Limit {
				smAdded = true
				for u := range c.sitemap {
					add(u)
				}
				continue
			}
			break
		}
		r := <-results
		inflight--
		if r.p == nil || ctx.Err() != nil && r.p.Err != "" {
			continue
		}
		if r.retry && tries[r.u] < 2 {
			tries[r.u]++
			total--
			c.slowDown()
			queue = append(queue, r.u)
			continue
		}
		c.pages[r.u] = r.p
		c.order = append(c.order, r.u)
		if r.p.Redirect != "" {
			add(r.p.Redirect)
		} else {
			count++
		}
		for _, l := range r.p.links {
			if l.Internal {
				add(l.URL)
			}
		}
		c.update("Crawling pages", count, min(count+len(queue)+inflight, c.opt.Limit), r.u)
	}
	c.trunc = len(queue) > 0 || ctx.Err() != nil
	if !smAdded {
		for u := range c.sitemap {
			if !c.queued[u] && !isFile(u) {
				c.trunc = true
			}
		}
	}
}

func (c *Crawler) fetchPage(ctx context.Context, u string) (*Page, bool) {
	p := &Page{URL: u, Depth: -1, InSitemap: c.sitemap[u]}
	f := c.get(ctx, "GET", u, maxBody)
	if f.err != nil {
		p.Err = errText(f.err)
		return p, f.status == 0
	}
	p.Status, p.Bytes, p.TTFB = f.status, len(f.body), int(f.ttfb.Milliseconds())
	p.ContentType, _, _ = strings.Cut(f.header.Get("Content-Type"), ";")
	if f.status == 429 || f.status == 503 {
		return p, true
	}
	if f.status >= 300 && f.status < 400 {
		if b, err := url.Parse(u); err == nil {
			if n, err := b.Parse(f.header.Get("Location")); err == nil && f.header.Get("Location") != "" {
				p.Redirect = normURL(n)
			}
		}
		return p, false
	}
	p.HTML = strings.Contains(strings.ToLower(p.ContentType), "html")
	p.headers = map[string]string{}
	for _, k := range []string{"Strict-Transport-Security", "X-Content-Type-Options", "X-Frame-Options", "Content-Security-Policy"} {
		p.headers[k] = f.header.Get(k)
	}
	if p.HTML && f.status == 200 {
		for _, v := range f.header.Values("X-Robots-Tag") {
			l := strings.ToLower(v)
			if i := strings.Index(l, ":"); i < 0 || strings.HasPrefix(l, "googlebot") {
				robotsDirectives(l[i+1:], p)
			}
		}
		c.parsePage(p, f.body)
	}
	return p, false
}

// probe checks one address without judging servers that merely dislike robots.
func (c *Crawler) probe(ctx context.Context, r *Resource, wantSize bool) {
	u := r.URL
	for hop := 0; hop < 8; hop++ {
		f := c.get(ctx, "HEAD", u, 0)
		size := int64(-1)
		if f.err == nil {
			if n, err := strconv.ParseInt(f.header.Get("Content-Length"), 10, 64); err == nil {
				size = n
			}
		}
		if f.err != nil || f.status >= 400 || (wantSize && f.status == 200 && size < 0) {
			lim := int64(2048)
			if wantSize {
				lim = 12 << 20
			}
			f = c.get(ctx, "GET", u, lim)
			size = int64(len(f.body))
		}
		if f.err != nil {
			r.Note = errText(f.err)
			r.State = "unsure"
			if r.Note == "domain not found" {
				r.State = "broken"
			}
			return
		}
		r.Status = f.status
		if f.status >= 300 && f.status < 400 && f.header.Get("Location") != "" {
			b, _ := url.Parse(u)
			n, err := b.Parse(f.header.Get("Location"))
			if err != nil {
				r.State = "unsure"
				return
			}
			u = normURL(n)
			continue
		}
		r.State = "ok"
		if f.status == 404 || f.status == 410 {
			r.State = "broken"
		} else if f.status >= 400 {
			r.State, r.Note = "unsure", "the server would not answer a checker"
		}
		if wantSize && f.status == 200 {
			r.Bytes = max(size, 0)
		}
		return
	}
	r.State, r.Note = "broken", "redirects in a loop"
}

func (c *Crawler) checkResources(ctx context.Context) {
	out, img, files := map[string]*Resource{}, map[string]*Resource{}, map[string]*Resource{}
	put := func(m map[string]*Resource, list *[]*Resource, u, page string) *Resource {
		r := m[u]
		if r == nil {
			r = &Resource{URL: u, NonSite: !c.internal(u)}
			m[u] = r
			*list = append(*list, r)
		}
		if r.Count == 0 || r.Pages[len(r.Pages)-1] != page {
			r.Count++
			if len(r.Pages) < 50 {
				r.Pages = append(r.Pages, page)
			}
		}
		return r
	}
	for _, u := range c.order {
		p := c.pages[u]
		for _, l := range p.links {
			if !l.Internal && c.opt.Outgoing && !unsafeLink.MatchString(l.URL) {
				put(out, &c.outgoing, l.URL, u)
			} else if l.Internal && isFile(l.URL) {
				put(files, &c.fileRes, l.URL, u)
			}
		}
		if c.opt.Images {
			for _, i := range p.images {
				r := put(img, &c.imgs, i.URL, u)
				r.NoAlt = r.NoAlt || !i.HasAlt
				if r.Alt == "" {
					r.Alt = i.Alt
				}
			}
		}
	}
	type job struct {
		r    *Resource
		size bool
	}
	var jobs []job
	for _, l := range []struct {
		list []*Resource
		size bool
	}{{c.fileRes, false}, {c.outgoing, false}, {c.imgs, true}} {
		for i, r := range l.list {
			if i >= 1500 {
				r.State, r.Note = "unsure", "not checked: over 1,500 addresses"
				continue
			}
			jobs = append(jobs, job{r, l.size})
		}
	}
	ch := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				if !j.r.NonSite {
					if c.wait(ctx) != nil {
						continue
					}
				}
				pc, cancel := context.WithTimeout(ctx, 25*time.Second)
				c.probe(pc, j.r, j.size)
				cancel()
				mu.Lock()
				done++
				c.update("Checking links and images", done, len(jobs), j.r.URL)
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			j.r.State, j.r.Note = "unsure", "not checked: the audit was stopped"
			continue
		}
		ch <- j
	}
	close(ch)
	wg.Wait()
}
