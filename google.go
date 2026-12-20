package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Google is reached with the user's own Google Cloud project: either a desktop app client
// (the user signs in) or a service account (no sign-in). Both only ask to read.
type GoogleAuth struct {
	Kind    string `json:"kind,omitempty"` // app or service
	ID      string `json:"id,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	Email   string `json:"email,omitempty"`
	Key     string `json:"key,omitempty"`
	KeyID   string `json:"keyId,omitempty"`
}

var (
	googleLogin = "https://accounts.google.com/o/oauth2/v2/auth"
	googleToken = "https://oauth2.googleapis.com/token"
	gscAPI      = "https://www.googleapis.com/webmasters/v3"
	inspectAPI  = "https://searchconsole.googleapis.com/v1/urlInspection/index:inspect"
	gaAdmin     = "https://analyticsadmin.googleapis.com/v1beta"
	gaData      = "https://analyticsdata.googleapis.com/v1beta"
)

const googleScope = "https://www.googleapis.com/auth/webmasters.readonly https://www.googleapis.com/auth/analytics.readonly"

var apiClient = &http.Client{Timeout: 100 * time.Second}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
func randomText() string  { b := make([]byte, 32); rand.Read(b); return b64(b) }

type googleState struct {
	mu       sync.Mutex
	token    string
	until    time.Time
	state    string
	verifier string
	redirect string
	started  time.Time
}

// setGoogleFile reads the JSON file that Google Cloud offers for download.
func (a *App) setGoogleFile(text string) (string, error) {
	var f struct {
		Type      string `json:"type"`
		Email     string `json:"client_email"`
		Key       string `json:"private_key"`
		KeyID     string `json:"private_key_id"`
		Installed *struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		} `json:"installed"`
		Web *struct{} `json:"web"`
	}
	if err := json.Unmarshal([]byte(text), &f); err != nil {
		return "", errors.New("that is not a JSON file from Google Cloud")
	}
	g := GoogleAuth{}
	switch {
	case f.Type == "service_account" && f.Key != "":
		g = GoogleAuth{Kind: "service", Email: f.Email, Key: f.Key, KeyID: f.KeyID}
		if _, err := parseKey(f.Key); err != nil {
			return "", err
		}
	case f.Installed != nil && f.Installed.ID != "":
		g = GoogleAuth{Kind: "app", ID: f.Installed.ID, Secret: f.Installed.Secret}
	case f.Web != nil:
		return "", errors.New("this client is for a web application. Create one with the type Desktop app")
	default:
		return "", errors.New("that file has no Google client or service account in it")
	}
	a.google.mu.Lock()
	a.google.token = ""
	a.google.mu.Unlock()
	return g.Kind, a.keys.edit(func() { a.keys.V.Google = g })
}

func parseKey(s string) (*rsa.PrivateKey, error) {
	p, _ := pem.Decode([]byte(s))
	if p == nil {
		return nil, errors.New("the key in that file could not be read")
	}
	if k, err := x509.ParsePKCS8PrivateKey(p.Bytes); err == nil {
		if r, ok := k.(*rsa.PrivateKey); ok {
			return r, nil
		}
	}
	if r, err := x509.ParsePKCS1PrivateKey(p.Bytes); err == nil {
		return r, nil
	}
	return nil, errors.New("the key in that file could not be read")
}

// googleStart gives the address of Google's own sign-in page.
func (a *App) googleStart(base string) (string, error) {
	a.keys.mu.Lock()
	g := a.keys.V.Google
	a.keys.mu.Unlock()
	if g.Kind != "app" {
		return "", errors.New("add the file from Google Cloud first")
	}
	s := &a.google
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.verifier, s.redirect, s.started = randomText(), randomText(), base+"/connected/google", time.Now()
	h := sha256.Sum256([]byte(s.verifier))
	q := url.Values{"client_id": {g.ID}, "redirect_uri": {s.redirect}, "response_type": {"code"}, "scope": {googleScope}, "state": {s.state},
		"code_challenge": {b64(h[:])}, "code_challenge_method": {"S256"}, "access_type": {"offline"}, "prompt": {"consent"}}
	return googleLogin + "?" + q.Encode(), nil
}

func (a *App) googleFinish(ctx context.Context, q url.Values) error {
	s := &a.google
	s.mu.Lock()
	ok := s.state != "" && q.Get("state") == s.state && time.Since(s.started) < 15*time.Minute
	ver, red := s.verifier, s.redirect
	s.state = ""
	s.mu.Unlock()
	if !ok {
		return errors.New("this sign-in is out of date. Press Connect in SEO Desk again")
	}
	if e := q.Get("error"); e != "" {
		return errors.New("Google did not give access. Press Connect again and allow both boxes")
	}
	a.keys.mu.Lock()
	g := a.keys.V.Google
	a.keys.mu.Unlock()
	t, err := tokenCall(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "client_id": {g.ID}, "client_secret": {g.Secret}, "redirect_uri": {red}, "code_verifier": {ver}})
	if err != nil {
		return err
	}
	if t.Refresh == "" {
		return errors.New("Google did not give lasting access. Press Connect again")
	}
	a.keepToken(t)
	return a.keys.edit(func() { a.keys.V.Google.Refresh = t.Refresh })
}

type token struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Error   string `json:"error"`
	Detail  string `json:"error_description"`
}

func tokenCall(ctx context.Context, v url.Values) (token, error) {
	var t token
	req, _ := http.NewRequestWithContext(ctx, "POST", googleToken, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := apiClient.Do(req)
	if err != nil {
		return t, errors.New("could not reach Google: " + errText(err))
	}
	defer res.Body.Close()
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t)
	if t.Error == "invalid_grant" {
		return t, errors.New("Google ended this connection. Open Connections and connect Google again. If it happens every week, set your Google Cloud app to In production")
	}
	if t.Access == "" {
		return t, fmt.Errorf("Google refused the sign-in: %s", strings.TrimSpace(t.Error+" "+t.Detail))
	}
	return t, nil
}
func (a *App) keepToken(t token) {
	a.google.mu.Lock()
	a.google.token, a.google.until = t.Access, time.Now().Add(time.Duration(t.Expires-90)*time.Second)
	a.google.mu.Unlock()
}

var errNoGoogle = errors.New("connect Google first, in Connections")

func (a *App) googleAccess(ctx context.Context) (string, error) {
	a.google.mu.Lock()
	t, until := a.google.token, a.google.until
	a.google.mu.Unlock()
	if t != "" && time.Now().Before(until) {
		return t, nil
	}
	a.keys.mu.Lock()
	g := a.keys.V.Google
	a.keys.mu.Unlock()
	v := url.Values{}
	switch {
	case g.Kind == "app" && g.Refresh != "":
		v = url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}, "client_id": {g.ID}, "client_secret": {g.Secret}}
	case g.Kind == "service":
		k, err := parseKey(g.Key)
		if err != nil {
			return "", err
		}
		h, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": g.KeyID})
		now := time.Now().Unix()
		c, _ := json.Marshal(map[string]any{"iss": g.Email, "scope": googleScope, "aud": "https://oauth2.googleapis.com/token", "iat": now, "exp": now + 3600})
		m := b64(h) + "." + b64(c)
		d := sha256.Sum256([]byte(m))
		sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, d[:])
		if err != nil {
			return "", err
		}
		v = url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {m + "." + b64(sig)}}
	default:
		return "", errNoGoogle
	}
	n, err := tokenCall(ctx, v)
	if err != nil {
		return "", err
	}
	a.keepToken(n)
	return n.Access, nil
}

func (a *App) googleCall(ctx context.Context, method, u string, in, out any) error {
	t, err := a.googleAccess(ctx)
	if err != nil {
		return err
	}
	var rd io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+t)
	req.Header.Set("Content-Type", "application/json")
	res, err := apiClient.Do(req)
	if err != nil {
		return errors.New("could not reach Google: " + errText(err))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 60<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(b, &e)
		msg := trunc(e.Error.Message, 260)
		if strings.Contains(msg, "has not been used") || strings.Contains(msg, "is disabled") {
			msg = "this Google service is not turned on in your Google Cloud project. " + msg
		}
		return fmt.Errorf("Google answered %d: %s", res.StatusCode, msg)
	}
	return json.Unmarshal(b, out)
}

type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *App) gscSites(ctx context.Context) ([]Choice, error) {
	var r struct {
		E []struct {
			URL   string `json:"siteUrl"`
			Level string `json:"permissionLevel"`
		} `json:"siteEntry"`
	}
	if err := a.googleCall(ctx, "GET", gscAPI+"/sites", nil, &r); err != nil {
		return nil, err
	}
	out := []Choice{}
	for _, e := range r.E {
		if e.Level != "siteUnverifiedUser" {
			out = append(out, Choice{e.URL, strings.TrimPrefix(e.URL, "sc-domain:")})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *App) gaProps(ctx context.Context) ([]Choice, error) {
	out, next := []Choice{}, ""
	for i := 0; i < 10; i++ {
		var r struct {
			A []struct {
				Name  string `json:"displayName"`
				Props []struct {
					ID   string `json:"property"`
					Name string `json:"displayName"`
				} `json:"propertySummaries"`
			} `json:"accountSummaries"`
			Next string `json:"nextPageToken"`
		}
		if err := a.googleCall(ctx, "GET", gaAdmin+"/accountSummaries?pageSize=200&pageToken="+url.QueryEscape(next), nil, &r); err != nil {
			return nil, err
		}
		for _, x := range r.A {
			for _, p := range x.Props {
				out = append(out, Choice{p.ID, p.Name + " (" + x.Name + ")"})
			}
		}
		if next = r.Next; next == "" {
			break
		}
	}
	return out, nil
}

// matchSite picks the Search Console property that covers a site.
func matchSite(l []Choice, site string) string {
	h, best := bareHost(site), ""
	for _, c := range l {
		if d := strings.TrimPrefix(c.ID, "sc-domain:"); d != c.ID {
			if d == h || strings.HasSuffix(h, "."+d) {
				return c.ID
			}
		} else if bareHost(c.ID) == h && (best == "" || strings.HasPrefix(c.ID, "https")) {
			best = c.ID
		}
	}
	return best
}

type gscRow struct {
	Keys        []string `json:"keys"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	CTR         float64  `json:"ctr"`
	Position    float64  `json:"position"`
}

func (a *App) gscQuery(ctx context.Context, prop string, dims []string, days, limit int) ([]gscRow, error) {
	end := time.Now().AddDate(0, 0, -2)
	in := map[string]any{"startDate": end.AddDate(0, 0, 1-days).Format("2006-01-02"), "endDate": end.Format("2006-01-02"), "dimensions": dims, "rowLimit": limit}
	var r struct {
		Rows []gscRow `json:"rows"`
	}
	err := a.googleCall(ctx, "POST", gscAPI+"/sites/"+url.PathEscape(prop)+"/searchAnalytics/query", in, &r)
	return r.Rows, err
}

func round(f float64, n int) float64 {
	p := 1.0
	for ; n > 0; n-- {
		p *= 10
	}
	return float64(int64(f*p+0.5)) / p
}

// syncGSC copies the last 90 days of Search Console into the site's tabs.
func (a *App) syncGSC(ctx context.Context, id string) error {
	prop := a.keys.site(id).GSC
	if prop == "" {
		return errors.New("choose a Search Console property first")
	}
	q, err := a.gscQuery(ctx, prop, []string{"query"}, 90, 5000)
	if err != nil {
		return err
	}
	p, err := a.gscQuery(ctx, prop, []string{"page"}, 90, 5000)
	if err != nil {
		return err
	}
	qp, err := a.gscQuery(ctx, prop, []string{"query", "page"}, 90, 25000)
	if err != nil {
		return err
	}
	d, err := a.gscQuery(ctx, prop, []string{"date"}, 90, 100)
	if err != nil {
		return err
	}
	top := map[string]gscRow{}
	for _, r := range qp {
		if len(r.Keys) == 2 {
			if o, ok := top[r.Keys[0]]; !ok || r.Impressions > o.Impressions {
				top[r.Keys[0]] = r
			}
		}
	}
	row := func(k string, r gscRow) Row {
		return Row{"id": newID(), k: r.Keys[0], "clicks": r.Clicks, "impressions": r.Impressions, "ctr": round(r.CTR*100, 1), "position": round(r.Position, 1)}
	}
	var qr, pr []Row
	for _, r := range q {
		x := row("query", r)
		if t, ok := top[r.Keys[0]]; ok {
			x["page"] = t.Keys[1]
		}
		qr = append(qr, x)
	}
	for _, r := range p {
		pr = append(pr, row("page", r))
	}
	days := [][3]any{}
	for _, r := range d {
		days = append(days, [3]any{r.Keys[0], r.Clicks, r.Impressions})
	}
	return a.store.replace(id, map[string][]Row{"gscq": qr, "gscp": pr}, map[string]any{"gscdays": days, "gscsync": time.Now().Format(time.RFC3339)})
}

// replace swaps whole tables that come from outside, in one step.
func (s *Store) replace(id string, tabs map[string][]Row, data map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.doc(id)
	if err != nil {
		return err
	}
	n := &Doc{Rev: d.Rev + 1, Tabs: map[string][]Row{}, Data: map[string]json.RawMessage{}}
	for k, v := range d.Tabs {
		n.Tabs[k] = v
	}
	for k, v := range d.Data {
		n.Data[k] = v
	}
	for k, v := range tabs {
		n.Tabs[k] = v
	}
	for k, v := range data {
		if n.Data[k], err = json.Marshal(v); err != nil {
			return err
		}
	}
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if err := writeFile(s.docPath(id), b); err != nil {
		return err
	}
	s.docs[id] = n
	return nil
}

type gaReport struct {
	Rows []struct {
		D []struct {
			V string `json:"value"`
		} `json:"dimensionValues"`
		M []struct {
			V string `json:"value"`
		} `json:"metricValues"`
	} `json:"rows"`
}

func (a *App) syncGA(ctx context.Context, id string) error {
	prop := a.keys.site(id).GA
	if prop == "" {
		return errors.New("choose an Analytics property first")
	}
	run := func(start, end string, dims, mets []string, limit int) ([][]any, error) {
		nm := func(l []string) []map[string]string {
			o := []map[string]string{}
			for _, x := range l {
				o = append(o, map[string]string{"name": x})
			}
			return o
		}
		in := map[string]any{"dateRanges": []map[string]string{{"startDate": start, "endDate": end}}, "dimensions": nm(dims), "metrics": nm(mets), "limit": limit}
		if len(dims) > 0 && dims[0] == "date" {
			in["orderBys"] = []any{map[string]any{"dimension": map[string]string{"dimensionName": "date"}}}
		}
		var r gaReport
		if err := a.googleCall(ctx, "POST", gaData+"/"+prop+":runReport", in, &r); err != nil {
			return nil, err
		}
		out := [][]any{}
		for _, x := range r.Rows {
			l := []any{}
			for _, d := range x.D {
				l = append(l, d.V)
			}
			for _, m := range x.M {
				var f float64
				fmt.Sscan(m.V, &f)
				l = append(l, round(f, 3))
			}
			out = append(out, l)
		}
		return out, nil
	}
	tot := []string{"activeUsers", "sessions", "screenPageViews", "engagementRate"}
	res := map[string]any{"at": time.Now().Format(time.RFC3339)}
	for _, j := range []struct {
		k, s, e string
		d, m    []string
		n       int
	}{{"now", "28daysAgo", "yesterday", nil, tot, 1}, {"before", "56daysAgo", "29daysAgo", nil, tot, 1}, {"days", "90daysAgo", "yesterday", []string{"date"}, []string{"activeUsers"}, 100},
		{"channels", "28daysAgo", "yesterday", []string{"sessionDefaultChannelGroup"}, []string{"sessions", "engagementRate"}, 15},
		{"pages", "28daysAgo", "yesterday", []string{"landingPage"}, []string{"sessions", "activeUsers", "engagementRate"}, 250},
		{"countries", "28daysAgo", "yesterday", []string{"country"}, []string{"activeUsers"}, 12}} {
		v, err := run(j.s, j.e, j.d, j.m, j.n)
		if err != nil {
			return err
		}
		res[j.k] = v
	}
	return a.store.replace(id, nil, map[string]any{"ga": res})
}

// inspect asks Google whether pages are in its index.
func (a *App) inspect(ctx context.Context, id string, urls []string) (map[string]any, error) {
	prop := a.keys.site(id).GSC
	if prop == "" {
		return nil, errors.New("choose a Search Console property first")
	}
	out := map[string]any{}
	var mu sync.Mutex
	var first error
	var wg sync.WaitGroup
	gate := make(chan bool, 4)
	for _, u := range urls[:min(len(urls), 20)] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gate <- true
			defer func() { <-gate }()
			var r struct {
				R struct {
					I struct {
						Verdict   string `json:"verdict"`
						Coverage  string `json:"coverageState"`
						Crawled   string `json:"lastCrawlTime"`
						Canonical string `json:"googleCanonical"`
					} `json:"indexStatusResult"`
				} `json:"inspectionResult"`
			}
			err := a.googleCall(ctx, "POST", inspectAPI, map[string]string{"inspectionUrl": u, "siteUrl": prop}, &r)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if first == nil {
					first = err
				}
				return
			}
			i := r.R.I
			out[u] = map[string]any{"ok": i.Verdict == "PASS", "state": i.Coverage, "crawled": i.Crawled, "canonical": i.Canonical, "at": time.Now().Format("2006-01-02")}
		}()
	}
	wg.Wait()
	if len(out) == 0 && first != nil {
		return nil, first
	}
	a.store.mu.Lock()
	d, err := a.store.doc(id)
	old := map[string]any{}
	if err == nil {
		json.Unmarshal(d.Data["indexed"], &old)
	}
	a.store.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for k, v := range out {
		old[k] = v
	}
	return out, a.store.replace(id, nil, map[string]any{"indexed": old})
}

// ---- Bing ----
var bingAPI = "https://ssl.bing.com/webmaster/api.svc/json"

func (a *App) bingCall(ctx context.Context, m string, q url.Values, out any) error {
	a.keys.mu.Lock()
	k := a.keys.V.Bing
	a.keys.mu.Unlock()
	if k == "" {
		return errors.New("add your Bing key first, in Connections")
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("apikey", k)
	req, _ := http.NewRequestWithContext(ctx, "GET", bingAPI+"/"+m+"?"+q.Encode(), nil)
	res, err := apiClient.Do(req)
	if err != nil {
		return errors.New("could not reach Bing")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 60<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("Bing refused the key or the site (code %d)", res.StatusCode)
	}
	return json.Unmarshal(b, &struct {
		D any `json:"d"`
	}{out})
}
func (a *App) bingSites(ctx context.Context) ([]Choice, error) {
	var l []struct {
		URL string `json:"Url"`
		OK  bool   `json:"IsVerified"`
	}
	if err := a.bingCall(ctx, "GetUserSites", nil, &l); err != nil {
		return nil, err
	}
	out := []Choice{}
	for _, x := range l {
		if x.OK {
			out = append(out, Choice{x.URL, x.URL})
		}
	}
	return out, nil
}
func (a *App) syncBing(ctx context.Context, id string) error {
	site := a.keys.site(id).Bing
	if site == "" {
		return errors.New("choose a Bing site first")
	}
	type stat struct {
		Query       string
		Clicks      float64
		Impressions float64
		Position    float64 `json:"AvgImpressionPosition"`
	}
	get := func(m, k string) ([]Row, error) {
		var l []stat
		if err := a.bingCall(ctx, m, url.Values{"siteUrl": {site}}, &l); err != nil {
			return nil, err
		}
		// Bing gives one line per week, so the weeks are added up.
		sum := map[string]*stat{}
		for _, x := range l {
			s := sum[x.Query]
			if s == nil {
				s = &stat{Query: x.Query}
				sum[x.Query] = s
			}
			s.Clicks += x.Clicks
			s.Impressions += x.Impressions
			s.Position += x.Position * x.Impressions
		}
		out := []Row{}
		for _, s := range sum {
			r := Row{"id": newID(), k: s.Query, "clicks": s.Clicks, "impressions": s.Impressions}
			if s.Impressions > 0 {
				r["ctr"], r["position"] = round(100*s.Clicks/s.Impressions, 1), round(s.Position/s.Impressions, 1)
			}
			out = append(out, r)
		}
		sort.Slice(out, func(i, j int) bool {
			x, y := out[i]["impressions"].(float64), out[j]["impressions"].(float64)
			return x > y || x == y && out[i][k].(string) < out[j][k].(string)
		})
		return out[:min(len(out), 5000)], nil
	}
	q, err := get("GetQueryStats", "query")
	if err != nil {
		return err
	}
	p, err := get("GetPageStats", "page")
	if err != nil {
		return err
	}
	return a.store.replace(id, map[string][]Row{"bingq": q, "bingp": p}, map[string]any{"bingsync": time.Now().Format(time.RFC3339)})
}
