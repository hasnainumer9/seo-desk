package main

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

//go:embed wpplugin/seo-desk-connector.php
var pluginFS embed.FS

// pluginZip is the helper plugin, ready for Plugins > Add New > Upload in WordPress.
func pluginZip() []byte {
	src, _ := pluginFS.ReadFile("wpplugin/seo-desk-connector.php")
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "seo-desk-connector/seo-desk-connector.php", Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	w.Write(src)
	z.Close()
	return b.Bytes()
}

type WPStatus struct {
	Version   string `json:"version"`
	SEO       string `json:"seo"`
	Name      string `json:"name"`
	User      string `json:"user"`
	Redirects bool   `json:"redirects"`
	Content   bool   `json:"content"`
}
type WPPage struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Edit    string `json:"edit"`
	SEO     string `json:"seo"`
	Desc    string `json:"desc"`
	Content string `json:"content"`
	Hash    string `json:"hash"`
	Builder bool   `json:"builder"`
	Can     bool   `json:"can"`
}

var errNoWP = errors.New("connect this website first, in Connections")
var errNoPlugin = errors.New("the SEO Desk Connector plugin is not active on this website. Install it from Connections")

func (a *App) siteOf(id string) (*Site, error) {
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	s := a.store.find(id)
	if s == nil {
		return nil, errors.New("site not found")
	}
	c := *s
	return &c, nil
}

// wp calls the website with the saved login. The login is only ever sent to the site it
// belongs to, and only over a secure connection.
func (a *App) wp(ctx context.Context, id, method, route string, in, out any) error {
	s, err := a.siteOf(id)
	if err != nil {
		return err
	}
	c := a.keys.site(id)
	if c.WPPass == "" {
		return errNoWP
	}
	base, err := url.Parse(c.WPURL)
	if err != nil || bareHost(c.WPURL) != bareHost(s.URL) || base.Scheme != "https" && os.Getenv("SEODESK_ALLOW_PRIVATE") != "1" {
		return errors.New("the saved website address is not secure or does not match this site. Connect it again")
	}
	var rd io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	path, q, _ := strings.Cut(route, "?")
	u := strings.TrimRight(c.WPURL, "/") + "/?rest_route=" + url.QueryEscape(path)
	if q != "" {
		u += "&" + q
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.WPUser, c.WPPass)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Cache-Control", "no-cache")
	cl := newClient()
	cl.Timeout = 90 * time.Second
	res, err := cl.Do(req) // never follows a redirect, so the login cannot travel elsewhere
	if err != nil {
		return errors.New("could not reach the website: " + errText(err))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 60<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		json.Unmarshal(b, &e)
		switch {
		case e.Code == "rest_no_route" && strings.HasPrefix(path, "/seo-desk"):
			return errNoPlugin
		case e.Code == "seo_desk":
			return errors.New(strings.TrimSuffix(e.Message, "."))
		case res.StatusCode == 401:
			return errors.New("WordPress did not accept the login. A security plugin may block application passwords, or the password was removed. Connect the website again")
		case res.StatusCode == 403 && e.Code == "":
			return errors.New("the website's firewall blocked SEO Desk. Allow it in your security plugin or Cloudflare")
		case res.StatusCode < 400:
			return errors.New("the website redirects to another address. Connect it again with the address visitors see")
		case e.Message != "":
			return fmt.Errorf("WordPress answered: %s", trunc(tagRE.ReplaceAllString(e.Message, ""), 200))
		}
		return fmt.Errorf("WordPress answered with code %d", res.StatusCode)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errors.New("the website did not answer like WordPress")
	}
	return nil
}

func (a *App) wpStatus(ctx context.Context, id string) (WPStatus, error) {
	var s WPStatus
	err := a.wp(ctx, id, "GET", "/seo-desk/v1/status", nil, &s)
	return s, err
}
func (a *App) wpPages(ctx context.Context, id string, urls []string) (map[string]WPPage, error) {
	m := map[string]WPPage{}
	return m, a.wp(ctx, id, "POST", "/seo-desk/v1/pages", map[string]any{"urls": urls}, &m)
}

type wpApplied struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Hash   string `json:"hash"`
	Media  int    `json:"media"`
}

func (a *App) wpApply(ctx context.Context, id string, v map[string]any) (wpApplied, error) {
	var r wpApplied
	return r, a.wp(ctx, id, "POST", "/seo-desk/v1/apply", v, &r)
}

// wpStart gives the address of WordPress' own "approve this app" screen.
func (a *App) wpStart(id, back string) (string, error) {
	s, err := a.siteOf(id)
	if err != nil {
		return "", err
	}
	ctx, stop := context.WithTimeout(context.Background(), 40*time.Second)
	defer stop()
	c := &Crawler{client: newClient()}
	f, final := c.getFollow(ctx, s.URL, 1<<20)
	if f.err != nil {
		return "", errors.New("could not open the website: " + errText(f.err))
	}
	if bareHost(final) != bareHost(s.URL) {
		return "", errors.New("the website now lives at another address")
	}
	u, _ := url.Parse(final)
	if u.Scheme != "https" && os.Getenv("SEODESK_ALLOW_PRIVATE") != "1" {
		return "", errors.New("the website needs https before it can be connected safely")
	}
	// WordPress may live in a folder, which its pages reveal in the API link.
	root := u.Scheme + "://" + u.Host
	if l := apiLink(f); l != "" && bareHost(l) == bareHost(final) {
		root = strings.TrimRight(strings.Split(strings.Split(l, "wp-json")[0], "?rest_route")[0], "/")
		root = strings.TrimSuffix(root, "/index.php")
	}
	st := randomText()
	a.wpWait.Lock()
	a.wpPending = wpPending{id, root, st, time.Now()}
	a.wpWait.Unlock()
	q := url.Values{"app_name": {"SEO Desk"}, "app_id": {"6f0e7a52-5f0e-4c7b-9a51-2f7c1c0f5e0d"}, "success_url": {back + "/connected/wordpress?state=" + st}, "reject_url": {back + "/connected/wordpress?state=" + st + "&no=1"}}
	return root + "/wp-admin/authorize-application.php?" + q.Encode(), nil
}

type wpPending struct {
	site, root, state string
	at                time.Time
}

func apiLink(f fetched) string {
	for _, l := range f.header.Values("Link") {
		if strings.Contains(l, "api.w.org") {
			if i, j := strings.Index(l, "<"), strings.Index(l, ">"); i >= 0 && j > i {
				return l[i+1 : j]
			}
		}
	}
	return ""
}

func (a *App) wpFinish(q url.Values) (string, error) {
	a.wpWait.Lock()
	p := a.wpPending
	a.wpPending = wpPending{}
	a.wpWait.Unlock()
	if p.state == "" || q.Get("state") != p.state || time.Since(p.at) > 20*time.Minute {
		return "", errors.New("this approval is out of date. Press Connect in SEO Desk again")
	}
	if q.Get("no") != "" || q.Get("password") == "" {
		return p.site, errors.New("WordPress did not give access")
	}
	return p.site, a.wpLogin(p.site, p.root, q.Get("user_login"), q.Get("password"))
}
func (a *App) wpLogin(id, root, user, pass string) error {
	return a.keys.editSite(id, func(c *SiteConn) { c.WPURL, c.WPUser, c.WPPass = root, user, strings.ReplaceAll(pass, " ", "") })
}
