package main

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Segment is one paragraph or heading inside the saved code of a WordPress post.
// Everything between segments (images, recipe cards, shortcodes, layout) is never touched.
type Segment struct {
	Tag        string // p, h2, h3, h4
	Start, End int    // the inner text
	After      int    // where something new may be added behind it
	Text       string
}

var (
	segRE      = regexp.MustCompile(`(?is)<(p|h2|h3|h4)(\s[^>]*)?>(.*?)</(p|h2|h3|h4)>`)
	blockTagRE = regexp.MustCompile(`(?i)<(p|div|h[1-6]|ul|ol|table|figure|blockquote|section|img|script|style|iframe|form|pre|hr|!--)`)
	nestRE     = regexp.MustCompile(`(?i)<(/?)(li|td|th|blockquote|figcaption|figure|pre|table)\b`)
	shortRE    = regexp.MustCompile(`\[/?[a-zA-Z][\w-]*[^\]]*\]`)
	tagRE      = regexp.MustCompile(`<[^>]*>`)
	hrefRE     = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']*)["']`)
	aRE        = regexp.MustCompile(`(?is)<a\b[^>]*?href\s*=\s*["']([^"']*)["'][^>]*>(.*?)</a>`)
	boldRE     = regexp.MustCompile(`(?is)<(strong|b)\b[^>]*>(.*?)</(strong|b)>`)
	closeWPRE  = regexp.MustCompile(`^\s*<!-- /wp:[^>]*-->`)
	chunkRE    = regexp.MustCompile(`(?s)[^\n].*?(?:\n\s*\n|\z)`)
)

func innerToMarks(s string) string {
	s = aRE.ReplaceAllStringFunc(s, func(m string) string {
		x := aRE.FindStringSubmatch(m)
		return "[" + tagRE.ReplaceAllString(x[2], "") + "](" + html.UnescapeString(x[1]) + ")"
	})
	s = boldRE.ReplaceAllString(s, "**$2**")
	return clean(html.UnescapeString(tagRE.ReplaceAllString(s, " ")))
}

func segments(raw string) []Segment {
	out := []Segment{}
	nested := func(at int) bool {
		n := 0
		for _, m := range nestRE.FindAllStringSubmatch(raw[:at], -1) {
			if m[1] == "/" {
				n--
			} else {
				n++
			}
		}
		return n > 0
	}
	for _, m := range segRE.FindAllStringSubmatchIndex(raw, -1) {
		tag, in := strings.ToLower(raw[m[2]:m[3]]), raw[m[6]:m[7]]
		if !strings.EqualFold(tag, raw[m[8]:m[9]]) || blockTagRE.MatchString(in) || shortRE.MatchString(in) || nested(m[0]) {
			continue
		}
		t := innerToMarks(in)
		if t == "" {
			continue
		}
		after := m[1]
		if c := closeWPRE.FindString(raw[after:]); c != "" {
			after += len(c)
		}
		out = append(out, Segment{tag, m[6], m[7], after, t})
	}
	// Older posts have plain paragraphs divided by empty lines, with no tags around them.
	if !strings.Contains(raw, "<!-- wp:") && !strings.Contains(strings.ToLower(raw), "<p") {
		for _, m := range chunkRE.FindAllStringIndex(raw, -1) {
			t := strings.TrimRight(raw[m[0]:m[1]], " \r\n\t")
			if blockTagRE.MatchString(t) || shortRE.MatchString(t) || nested(m[0]) || len(strings.Fields(t)) < 4 {
				continue
			}
			out = append(out, Segment{"p", m[0], m[0] + len(t), m[0] + len(t), innerToMarks(t)})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	}
	return out
}

var (
	mdLink = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^\s)]+|/[^\s)]*)\)`)
	mdBold = regexp.MustCompile(`\*\*(.+?)\*\*`)
	mdHead = regexp.MustCompile(`^(#{2,4})\s+(.+)`)
	mdItem = regexp.MustCompile(`^(?:[-*]|\d+[.)])\s+(.*)`)
)

// inlineHTML turns simple marks into safe HTML. Anything else the AI wrote is shown as text.
func inlineHTML(s string) string {
	s = html.EscapeString(s)
	s = mdLink.ReplaceAllString(s, `<a href="$2">$1</a>`)
	return mdBold.ReplaceAllString(s, "<strong>$1</strong>")
}

// blocksHTML turns marks into HTML, in the block format when the post uses blocks.
func blocksHTML(md string, wp bool) string {
	wrap := func(name, attrs, h string) string {
		if !wp {
			return h
		}
		return "<!-- wp:" + name + attrs + " -->\n" + h + "\n<!-- /wp:" + name + " -->"
	}
	out := []string{}
	for _, b := range regexp.MustCompile(`\n\s*\n`).Split(strings.TrimSpace(strings.ReplaceAll(md, "\r", "")), -1) {
		lines := strings.Split(strings.TrimSpace(b), "\n")
		if m := mdHead.FindStringSubmatch(lines[0]); m != nil {
			n, at := len(m[1]), ""
			if n != 2 {
				at = fmt.Sprintf(` {"level":%d}`, n)
			}
			cl := ""
			if wp {
				cl = ` class="wp-block-heading"`
			}
			out = append(out, wrap("heading", at, fmt.Sprintf("<h%d%s>%s</h%d>", n, cl, inlineHTML(m[2]), n)))
			lines = lines[1:]
		}
		if len(lines) == 0 {
			continue
		}
		items, ord := []string{}, regexp.MustCompile(`^\d`).MatchString(lines[0])
		for _, l := range lines {
			if m := mdItem.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
				items = append(items, wrap("list-item", "", "<li>"+inlineHTML(m[1])+"</li>"))
			}
		}
		switch {
		case len(items) == len(lines):
			t, at, cl := "ul", "", ""
			if ord {
				t, at = "ol", ` {"ordered":true}`
			}
			if wp {
				cl = ` class="wp-block-list"`
			}
			out = append(out, wrap("list", at, "<"+t+cl+">"+strings.Join(items, "\n")+"</"+t+">"))
		default:
			out = append(out, wrap("paragraph", "", "<p>"+inlineHTML(strings.Join(lines, " "))+"</p>"))
		}
	}
	return strings.Join(out, "\n\n")
}

// Edit is one change the AI suggests inside an article.
type Edit struct {
	N   int    `json:"n"`  // segment number, from 1
	Do  string `json:"do"` // replace or after
	New string `json:"text"`
	Why string `json:"why,omitempty"`
	Old string `json:"old,omitempty"`
	Off bool   `json:"off,omitempty"` // the user unticked it
}

// checkEdits keeps the edits that are safe, and drops the rest.
func checkEdits(raw string, in []Edit) []Edit {
	seg, seen, out := segments(raw), map[string]bool{}, []Edit{}
	for _, e := range in {
		e.New = strings.TrimSpace(e.New)
		key := fmt.Sprint(e.N, e.Do)
		if e.N < 1 || e.N > len(seg) || e.New == "" || seen[key] || len(out) >= 14 {
			continue
		}
		s := seg[e.N-1]
		e.Old = s.Text
		switch e.Do {
		case "replace":
			e.New = strings.TrimSpace(strings.TrimLeft(e.New, "#"))
			if e.New == s.Text || strings.Contains(e.New, "\n") {
				continue
			}
			lost := false
			for _, h := range hrefRE.FindAllStringSubmatch(raw[s.Start:s.End], -1) {
				lost = lost || !strings.Contains(e.New, "]("+html.UnescapeString(h[1])+")")
			}
			if lost { // a rewrite must keep every link the paragraph had
				continue
			}
		case "after":
		default:
			continue
		}
		seen[key] = true
		out = append(out, e)
	}
	return out
}

// applyEdits writes the ticked edits into the saved code, last one first so positions stay right.
func applyEdits(raw string, in []Edit) (string, error) {
	seg, wp := segments(raw), strings.Contains(raw, "<!-- wp:")
	type cut struct {
		a, b int
		s    string
	}
	cuts := []cut{}
	for _, e := range in {
		if e.Off {
			continue
		}
		if e.N < 1 || e.N > len(seg) || seg[e.N-1].Text != e.Old {
			return "", errors.New("this page was edited since. Ask for a new suggestion")
		}
		s := seg[e.N-1]
		if e.Do == "replace" {
			cuts = append(cuts, cut{s.Start, s.End, inlineHTML(e.New)})
		} else {
			cuts = append(cuts, cut{s.After, s.After, "\n\n" + blocksHTML(e.New, wp)})
		}
	}
	if len(cuts) == 0 {
		return "", errors.New("no change is ticked")
	}
	sort.SliceStable(cuts, func(i, j int) bool { return cuts[i].a > cuts[j].a })
	for _, c := range cuts {
		raw = raw[:c.a] + c.s + raw[c.b:]
	}
	return raw, nil
}

func sameSite(u, site string) bool {
	x, err := url.Parse(u)
	return err == nil && (x.Scheme == "https" || x.Scheme == "http") && bareHost(u) == bareHost(site)
}
