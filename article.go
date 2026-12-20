package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"seodesk/internal/html"
)

// Article is the main text of a live page, as simple marks: ## headings, lists, links, bold.
type Article struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Desc    string `json:"desc"`
	H1      string `json:"h1"`
	Text    string `json:"text"`
	Words   int    `json:"words"`
	Builder bool   `json:"-"`
}

var skipClass = regexp.MustCompile(`(?i)(^|[\s_-])(comment|comments|respond|related|share|sharing|social|breadcrumb|breadcrumbs|sidebar|widget|toc|newsletter|author-box|post-navigation|nav-links|jp-relatedposts|ez-toc|cookie)([\s_-]|$)`)

func readArticle(ctx context.Context, u string) (*Article, error) {
	c := &Crawler{update: func(string, int, int, string) {}, client: newClient(), sitemap: map[string]bool{}}
	f, final := c.getFollow(ctx, u, maxBody)
	if f.err != nil {
		return nil, fmt.Errorf("could not open the page: %s", errText(f.err))
	}
	if f.status != 200 {
		return nil, fmt.Errorf("the page answered with code %d", f.status)
	}
	return parseArticle(string(f.body), final)
}

func parseArticle(src, u string) (*Article, error) {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil, err
	}
	a := &Article{URL: u}
	base, _ := url.Parse(u)
	var best *html.Node
	bestN := 0
	var body *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			cl := av(n, "class")
			switch n.Data {
			case "title":
				if a.Title == "" && n.Parent != nil && n.Parent.Data == "head" {
					a.Title = nodeText(n)
				}
			case "meta":
				if strings.EqualFold(av(n, "name"), "description") && a.Desc == "" {
					a.Desc = av(n, "content")
				}
			case "h1":
				if a.H1 == "" {
					a.H1 = nodeText(n)
				}
			case "body":
				body = n
				a.Builder = strings.Contains(cl, "elementor-page")
			}
			// The article body WordPress themes use first, then <article>, then <main>.
			w := 0
			switch {
			case regexp.MustCompile(`(^|\s)(entry-content|post-content|article-content|td-post-content)(\s|$)`).MatchString(cl):
				w = 3
			case n.Data == "article":
				w = 2
			case n.Data == "main" || av(n, "role") == "main":
				w = 1
			}
			if w > 0 {
				if l := w*1e7 + min(len(nodeText(n)), 9e6); l > bestN {
					best, bestN = n, l
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if best == nil {
		best = body
	}
	if best == nil {
		return nil, errors.New("no text was found on the page")
	}
	var out []string
	put := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	var inline func(*html.Node) string
	inline = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return spaceRE.ReplaceAllString(n.Data, " ")
		}
		s := ""
		if n.Type != html.ElementNode {
			return s
		}
		switch n.Data {
		case "script", "style", "noscript", "template", "svg", "button", "form", "iframe":
			return ""
		case "br":
			return " "
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			s += inline(c)
		}
		t := strings.TrimSpace(s)
		switch n.Data {
		case "a":
			if h, err := base.Parse(av(n, "href")); err == nil && t != "" && strings.HasPrefix(h.Scheme, "http") {
				return "[" + t + "](" + h.String() + ")"
			}
		case "strong", "b":
			if t != "" {
				return "**" + t + "**"
			}
		}
		return s
	}
	var blocks func(*html.Node)
	blocks = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				if t := clean(c.Data); len(t) > 40 {
					put(t)
				}
				continue
			}
			if c.Type != html.ElementNode || skipClass.MatchString(av(c, "class")) || skipClass.MatchString(av(c, "id")) {
				continue
			}
			switch c.Data {
			case "script", "style", "noscript", "template", "nav", "aside", "footer", "form", "svg", "button", "iframe":
			case "h1":
			case "h2", "h3", "h4", "h5", "h6":
				if t := strings.ReplaceAll(clean(inline(c)), "**", ""); t != "" {
					put(strings.Repeat("#", min(int(c.Data[1]-'0'), 4)) + " " + t)
				}
			case "p", "blockquote", "figcaption":
				put(clean(inline(c)))
			case "ul", "ol":
				l, i := []string{}, 0
				for li := c.FirstChild; li != nil; li = li.NextSibling {
					if li.Type == html.ElementNode && li.Data == "li" {
						i++
						m := "- "
						if c.Data == "ol" {
							m = fmt.Sprintf("%d. ", i)
						}
						if t := clean(inline(li)); t != "" {
							l = append(l, m+t)
						}
					}
				}
				put(strings.Join(l, "\n"))
			case "table":
				put(nodeText(c))
			default:
				blocks(c)
			}
		}
	}
	blocks(best)
	a.Text = strings.Join(out, "\n\n")
	a.Words = len(strings.Fields(a.Text))
	if a.Words < 5 {
		return nil, errors.New("almost no text was found. The page may be built in the browser")
	}
	return a, nil
}

// originality finds sentences of a draft that also stand on other pages.
type Copied struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

var sentenceRE = regexp.MustCompile(`[^.!?\n]+[.!?]*`)
var markRE = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)|[*#]+`)
var wordRE = regexp.MustCompile(`[\p{L}\p{N}]+`)

func shingles(s string) []string {
	w := wordRE.FindAllString(strings.ToLower(markRE.ReplaceAllString(s, "$1")), -1)
	o := []string{}
	for i := 0; i+5 <= len(w); i++ {
		o = append(o, strings.Join(w[i:i+5], " "))
	}
	return o
}
func copied(draft string, other map[string]string) (pct int, out []Copied) {
	sets := map[string]map[string]bool{}
	for u, t := range other {
		m := map[string]bool{}
		for _, s := range shingles(t) {
			m[s] = true
		}
		sets[u] = m
	}
	all, bad := 0, 0
	out = []Copied{}
	for _, s := range sentenceRE.FindAllString(markRE.ReplaceAllString(draft, "$1"), -1) {
		sh := shingles(s)
		if len(sh) < 3 { // under eight words says nothing
			continue
		}
		n := len(sh) + 4
		all += n
		for _, u := range sortedKeys(toSet(other)) {
			k := 0
			for _, x := range sh {
				if sets[u][x] {
					k++
				}
			}
			if k*10 >= len(sh)*6 {
				bad += n
				out = append(out, Copied{strings.TrimSpace(s), u})
				break
			}
		}
	}
	if all == 0 {
		return 100, out
	}
	return 100 - (100*bad+all/2)/all, out
}
func toSet(m map[string]string) map[string]bool {
	o := map[string]bool{}
	for k := range m {
		o[k] = true
	}
	return o
}
