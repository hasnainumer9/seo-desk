package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"seodesk/internal/html"
)

type Link struct {
	URL      string `json:"url"`
	Text     string `json:"text"`
	NoFollow bool   `json:"nofollow,omitempty"`
	Internal bool   `json:"internal,omitempty"`
}
type Image struct {
	URL    string `json:"url"`
	Alt    string `json:"alt"`
	HasAlt bool   `json:"hasAlt"`
	HasDim bool   `json:"hasDim"`
}
type Hreflang struct{ Lang, URL string }

type Page struct {
	URL         string   `json:"url"`
	Status      int      `json:"status"`
	Err         string   `json:"err,omitempty"`
	Redirect    string   `json:"redirect,omitempty"`
	ContentType string   `json:"type,omitempty"`
	Bytes       int      `json:"bytes"`
	TTFB        int      `json:"ttfb"`
	HTML        bool     `json:"html"`
	Titles      []string `json:"titles,omitempty"`
	Descs       []string `json:"descs,omitempty"`
	H1          []string `json:"h1,omitempty"`
	H2          int      `json:"h2"`
	Words       int      `json:"words"`
	Canonicals  []string `json:"canonicals,omitempty"`
	NoIndex     bool     `json:"noindex,omitempty"`
	NoFollow    bool     `json:"nofollow,omitempty"`
	Schema      []string `json:"schema,omitempty"`
	Depth       int      `json:"depth"` // -1 = not reachable by links from the home page
	InSitemap   bool     `json:"inSitemap"`
	Inlinks     []string `json:"inlinks,omitempty"`
	InlinkCount int      `json:"inlinkCount"`
	OutInternal int      `json:"outInternal"`
	OutExternal int      `json:"outExternal"`
	ImageCount  int      `json:"imageCount"`
	Issues      []string `json:"issues,omitempty"`

	links       []Link
	images      []Image
	hreflangs   []Hreflang
	badJSONLD   []string
	schemaMiss  []string
	ogTitle     bool
	ogImage     bool
	twitter     bool
	metaKeyword bool
	viewport    bool
	lang        bool
	textRatio   float64
	textHash    string
	headSig     string
	mixed       []string
	headers     map[string]string
	scripts     int
	story       bool
}

func (p *Page) Indexable() bool { return p.HTML && p.Status == 200 && !p.NoIndex }
func (p *Page) Title() string {
	if len(p.Titles) > 0 {
		return p.Titles[0]
	}
	return ""
}

var spaceRE = regexp.MustCompile(`\s+`)

func clean(s string) string { return strings.TrimSpace(spaceRE.ReplaceAllString(s, " ")) }

func attr(n *html.Node, k string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val, true
		}
	}
	return "", false
}
func av(n *html.Node, k string) string { v, _ := attr(n, k); return strings.TrimSpace(v) }

// nodeText is the visible text of an element.
func nodeText(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template":
				return
			case "br", "p", "div", "li", "span", "td":
				b.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return clean(b.String())
}

// linkName is what a link is called: its text, or the label/alt text standing in for it.
func linkName(n *html.Node) string {
	if t := nodeText(n); t != "" {
		return t
	}
	for _, k := range []string{"aria-label", "title"} {
		if v := av(n, k); v != "" {
			return v
		}
	}
	if av(n, "aria-labelledby") != "" {
		return "(labelled elsewhere)"
	}
	out := ""
	var f func(*html.Node)
	f = func(n *html.Node) {
		if out != "" {
			return
		}
		if n.Type == html.ElementNode {
			if n.Data == "img" {
				out = av(n, "alt")
			} else if n.Data == "svg" || n.Data == "i" || n.Data == "span" {
				out = av(n, "aria-label")
			}
		}
		if n.Type == html.ElementNode && n.Data == "title" {
			out = nodeText(n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return out
}

func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	head := strings.ToLower(string(b[:min(len(b), 2048)]))
	if strings.Contains(head, "utf-8") {
		return strings.ToValidUTF8(string(b), "\ufffd")
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// countWords treats scripts written without spaces as about two characters a word.
func countWords(s string) int {
	n, dense, in := 0, 0, false
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer) {
			dense++
			in = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !in {
				n++
			}
			in = true
		} else if r != '\'' && r != '’' && r != '-' && !unicode.Is(unicode.M, r) {
			in = false
		}
	}
	return n + dense/2
}

func robotsDirectives(s string, p *Page) {
	for _, d := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == ' ' }) {
		switch d {
		case "noindex":
			p.NoIndex = true
		case "nofollow":
			p.NoFollow = true
		case "none":
			p.NoIndex, p.NoFollow = true, true
		}
	}
}

func (c *Crawler) parsePage(p *Page, body []byte) {
	doc, err := html.ParseWithOptions(strings.NewReader(toUTF8(body)), html.ParseOptionEnableScripting(false))
	if err != nil {
		return
	}
	base, _ := url.Parse(p.URL)
	resolve := func(s string) string {
		s = strings.TrimSpace(s)
		u, err := base.Parse(s)
		if err != nil || s == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return ""
		}
		return normURL(u)
	}
	var text, heads strings.Builder
	type ctx struct{ chrome, noscript, main, svg, head bool }
	var walk func(*html.Node, ctx)
	mixed := func(s string) {
		if base.Scheme == "https" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "http://") {
			p.mixed = append(p.mixed, strings.TrimSpace(s))
		}
	}
	walk = func(n *html.Node, x ctx) {
		if n.Type == html.TextNode && !x.chrome && !x.noscript && !x.svg && !x.head {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "amp-story":
				p.story = true
			case "base":
				if u := resolve(av(n, "href")); u != "" {
					base, _ = url.Parse(u)
				}
			case "html":
				p.lang = av(n, "lang") != "" || av(n, "xml:lang") != ""
			case "head":
				x.head = true
			case "svg":
				x.svg = true
			case "noscript":
				x.noscript = true
			case "main", "article":
				x.main = true
			case "nav", "footer", "aside":
				x.chrome = true
			case "header":
				if !x.main {
					x.chrome = true
				}
			case "title":
				if !x.svg {
					if t := nodeText(n); t != "" {
						p.Titles = append(p.Titles, t)
					}
				}
			case "style", "template":
				return
			case "script":
				p.scripts++
				if strings.EqualFold(av(n, "type"), "application/ld+json") {
					raw := ""
					if n.FirstChild != nil {
						raw = n.FirstChild.Data
					}
					readSchema(p, raw)
				} else if s := av(n, "src"); s != "" {
					mixed(s)
				}
				return
			case "iframe":
				mixed(av(n, "src"))
			case "meta":
				name := strings.ToLower(av(n, "name"))
				if name == "" {
					name = strings.ToLower(av(n, "property"))
				}
				v := clean(av(n, "content"))
				switch name {
				case "description":
					if v != "" {
						p.Descs = append(p.Descs, v)
					}
				case "robots", "googlebot":
					robotsDirectives(v, p)
				case "keywords":
					p.metaKeyword = p.metaKeyword || v != ""
				case "viewport":
					p.viewport = true
				case "og:title":
					p.ogTitle = v != ""
				case "og:image", "og:image:url", "og:image:secure_url":
					p.ogImage = p.ogImage || v != ""
				case "twitter:card":
					p.twitter = v != ""
				}
			case "link":
				rel := " " + strings.ToLower(av(n, "rel")) + " "
				h := av(n, "href")
				if strings.Contains(rel, " canonical ") {
					if u := resolve(h); u != "" {
						p.Canonicals = append(p.Canonicals, u)
					}
				}
				if strings.Contains(rel, " alternate ") && av(n, "hreflang") != "" {
					p.hreflangs = append(p.hreflangs, Hreflang{av(n, "hreflang"), resolve(h)})
				}
				if strings.Contains(rel, " stylesheet ") {
					mixed(h)
				}
			case "h1":
				if t := nodeText(n); t != "" {
					p.H1 = append(p.H1, t)
				} else if t := linkName(n); t != "" {
					p.H1 = append(p.H1, t)
				}
			case "h2":
				p.H2++
				fallthrough
			case "h3":
				if !x.chrome {
					heads.WriteString(strings.ToLower(nodeText(n)) + "|")
				}
			case "a":
				if h, ok := attr(n, "href"); ok {
					h = strings.TrimSpace(h)
					if u := resolve(h); u != "" && !strings.HasPrefix(h, "#") {
						p.links = append(p.links, Link{u, trunc(linkName(n), 120),
							strings.Contains(strings.ToLower(av(n, "rel")), "nofollow"), c.internal(u)})
					}
				}
			case "img":
				if !x.noscript {
					src := av(n, "src")
					if src == "" || strings.HasPrefix(src, "data:") {
						for _, k := range []string{"data-src", "data-lazy-src", "data-original"} {
							if v := av(n, k); v != "" {
								src = v
								break
							}
						}
					}
					mixed(src)
					if u := resolve(src); u != "" {
						alt, has := attr(n, "alt")
						if av(n, "role") == "presentation" || av(n, "aria-hidden") == "true" {
							has = true
						}
						p.images = append(p.images, Image{u, clean(alt), has, av(n, "width") != "" && av(n, "height") != ""})
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, x)
		}
	}
	walk(doc, ctx{})
	t := clean(text.String())
	p.Words = countWords(t)
	if len(body) > 0 {
		p.textRatio = float64(len(t)) / float64(len(body))
	}
	h := sha1.Sum([]byte(strings.ToLower(t)))
	p.textHash = hex.EncodeToString(h[:])
	if strings.Count(heads.String(), "|") >= 3 {
		p.headSig = heads.String()
	}
	p.ImageCount = len(p.images)
	for _, l := range p.links {
		if l.Internal {
			p.OutInternal++
		} else {
			p.OutExternal++
		}
	}
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

var localTypes = map[string]bool{}

func init() {
	for _, t := range strings.Fields(`LocalBusiness Plumber Electrician HVACBusiness RoofingContractor GeneralContractor HousePainter Locksmith MovingCompany HomeAndConstructionBusiness Dentist Optician Physician MedicalBusiness MedicalClinic Pharmacy VeterinaryCare LegalService Attorney Notary AccountingService FinancialService InsuranceAgency RealEstateAgent Restaurant Bakery CafeOrCoffeeShop BarOrPub FoodEstablishment FastFoodRestaurant Store AutoRepair AutoDealer AutoBodyShop AutomotiveBusiness BeautySalon HairSalon NailSalon DaySpa HealthAndBeautyBusiness HealthClub ExerciseGym SportsActivityLocation ProfessionalService EmergencyService Hotel LodgingBusiness DryCleaningOrLaundry ChildCare TravelAgency TattooParlor ClothingStore FurnitureStore HardwareStore JewelryStore Florist PetStore`) {
		localTypes[t] = true
	}
}

func readSchema(p *Page, raw string) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "<!--"), "-->")
	if strings.TrimSpace(raw) == "" {
		return
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		p.badJSONLD = append(p.badJSONLD, err.Error())
		return
	}
	has := func(m map[string]any, k string) bool {
		switch x := m[k].(type) {
		case nil:
			return false
		case string:
			return strings.TrimSpace(x) != ""
		case []any:
			return len(x) > 0
		case map[string]any:
			return len(x) > 0
		}
		return true
	}
	var top func(any)
	top = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				top(e)
			}
		case map[string]any:
			if g, ok := x["@graph"]; ok {
				top(g)
			}
			var types []string
			switch t := x["@type"].(type) {
			case string:
				types = []string{t}
			case []any:
				for _, e := range t {
					if s, ok := e.(string); ok {
						types = append(types, s)
					}
				}
			}
			var miss []string
			local := false
			for _, t := range types {
				t = strings.TrimPrefix(strings.TrimPrefix(t, "https://schema.org/"), "http://schema.org/")
				p.Schema = append(p.Schema, t)
				local = local || localTypes[t]
				if t == "Product" {
					if !has(x, "name") {
						miss = append(miss, "name")
					}
					if !has(x, "offers") && !has(x, "review") && !has(x, "aggregateRating") {
						miss = append(miss, "offers, review or aggregateRating")
					}
					offers, _ := x["offers"].([]any)
					if o, ok := x["offers"].(map[string]any); ok {
						offers = []any{o}
					}
					if len(offers) > 0 {
						if o, ok := offers[0].(map[string]any); ok && !(len(o) == 1 && has(o, "@id")) {
							spec := has(o, "priceSpecification")
							if !has(o, "price") && !has(o, "lowPrice") && !spec {
								miss = append(miss, "price")
							}
							if !has(o, "priceCurrency") && !spec {
								miss = append(miss, "priceCurrency")
							}
							if !has(o, "availability") && !has(o, "lowPrice") {
								miss = append(miss, "availability")
							}
						}
					}
				}
			}
			if local {
				for _, k := range []string{"name", "address", "telephone"} {
					if !has(x, k) {
						miss = append(miss, k)
					}
				}
			}
			if len(miss) > 0 {
				p.schemaMiss = append(p.schemaMiss, strings.Join(types, "/")+" is missing "+strings.Join(miss, ", "))
			}
		}
	}
	top(v)
}
