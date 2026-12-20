package main

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Rule struct {
	ID      string `json:"id"`
	Group   string `json:"group"`
	Level   string `json:"level"` // error, warning, notice
	Title   string `json:"title"`
	Why     string `json:"why"`
	Fix     string `json:"fix"`
	Habit   bool   `json:"habit,omitempty"` // a working guideline, not a Google requirement
	SiteFix bool   `json:"site,omitempty"`  // one fix for the whole site
}
type Item struct {
	URL     string   `json:"url"`
	Detail  string   `json:"detail,omitempty"`
	Sources []string `json:"sources,omitempty"`
	More    int      `json:"more,omitempty"`
}
type Issue struct {
	Rule
	Count int    `json:"count"`
	Items []Item `json:"items"`
}
type Summary struct {
	ID       string    `json:"id"`
	Date     time.Time `json:"date"`
	Score    int       `json:"score"`
	Pages    int       `json:"pages"`
	Index    int       `json:"indexable"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
	Notices  int       `json:"notices"`
	AvgTTFB  int       `json:"avgTtfb"`
	Seconds  int       `json:"seconds"`
}
type Audit struct {
	Summary
	Site      string         `json:"site"`
	Start     string         `json:"start"`
	Options   Options        `json:"options"`
	Truncated bool           `json:"truncated"`
	Stopped   bool           `json:"stopped"`
	NotJudged int            `json:"notJudged"`
	Notes     []string       `json:"notes"`
	Codes     map[string]int `json:"codes"`
	Sitemaps  []string       `json:"sitemaps"`
	Issues    []Issue        `json:"issues"`
	PageList  []*Page        `json:"pageList"`
	Outgoing  []*Resource    `json:"outgoing"`
	ImageList []*Resource    `json:"imageList"`
	Speed     []Speed        `json:"speed"`
}

var ruleList = []Rule{
	{"http_4xx", "Response codes", "error", "Broken pages (4xx)", "Visitors and Google hit a dead end, and links pointing here are wasted.", "Restore the page, redirect it to the closest match, or update the links that point to it.", false, false},
	{"http_5xx", "Response codes", "error", "Server errors (5xx)", "The server failed to show the page. Google slows its crawling and drops pages that keep failing.", "Check the hosting error log for these addresses, or send them to the host.", false, false},
	{"no_answer", "Response codes", "error", "Pages that did not answer", "The page timed out or the connection failed, so nobody could read it.", "Open the page yourself. If it loads, run the audit again. If not, ask the host.", false, false},
	{"access_denied", "Response codes", "warning", "Access refused (401 or 403)", "The server refused the crawler. This may be a login page, or a firewall that only blocks crawlers.", "Open the page in a private window. If visitors see it normally, no change is needed apart from allowing the crawler.", false, false},
	{"redirect_loop", "Response codes", "error", "Redirect loops", "The redirects lead back to themselves, so the page can never open.", "Remove the circular redirect rule and point the address straight at the final page.", false, false},
	{"redirect_chain", "Response codes", "warning", "Redirect chains", "Each extra hop slows visitors, and Google may stop following long chains.", "Point the first address directly at the final page.", false, false},
	{"links_redirect", "Response codes", "notice", "Internal links to redirects", "The link works but takes a detour each time.", "Change the links to use the final address.", false, false},
	{"robots_blocked", "Response codes", "notice", "Pages blocked by robots.txt", "Google cannot read these pages. That is right for carts and account pages, but wrong for pages you want found.", "Look through the list. If a page should rank, remove the line in robots.txt that blocks it.", false, false},

	{"url_long", "URLs", "notice", "URL over 115 characters", "Long addresses are harder to read and share.", "Use shorter slugs on new pages. Do not change a URL that already ranks just for this.", true, false},
	{"url_upper", "URLs", "notice", "Capital letters in the URL", "/Page and /page can count as two different pages.", "Use lowercase on new pages, and redirect if you change an old one.", false, false},
	{"url_underscore", "URLs", "notice", "Underscores in the URL", "Google recommends hyphens between words.", "Use hyphens on new pages. Leave old URLs that rank alone.", false, false},
	{"url_params", "URLs", "notice", "URLs with parameters", "Filters and tracking codes can create many copies of one page.", "Make sure each copy has a canonical pointing at the clean address.", false, false},
	{"url_ascii", "URLs", "notice", "Special characters in the URL", "They turn into long codes when the address is copied.", "Use plain letters, numbers and hyphens on new pages, unless the site is in a non-Latin script.", true, false},
	{"url_slashes", "URLs", "warning", "Double slashes in the URL", "Usually a mistake in a link, and it can create a duplicate page.", "Fix the link or template that adds the extra slash.", false, false},

	{"title_missing", "Page titles", "error", "Missing title", "The title is the main line Google shows, and a strong hint of the topic.", "Write a unique title with the main keyword near the start.", false, false},
	{"title_dup", "Page titles", "warning", "Duplicate titles", "Google and visitors cannot tell these pages apart.", "Give each page its own title, or merge pages that cover the same thing.", false, false},
	{"title_multi", "Page titles", "warning", "More than one title tag", "Google picks one, and it may not be yours.", "Keep one. This usually means the theme and an SEO plugin are both adding a title.", false, false},
	{"title_long", "Page titles", "notice", "Title over 60 characters", "The end may be cut off in results. Google still reads all of it.", "Keep the important words in the first 60 characters.", true, false},
	{"title_short", "Page titles", "notice", "Title under 30 characters", "There is probably room to say more.", "Add a useful detail such as the service, the city or the benefit.", true, false},

	{"desc_missing", "Meta descriptions", "notice", "Missing meta description", "Google writes its own snippet, which may not sell the page.", "Write one for your important pages first: what the page offers and why to click.", false, false},
	{"desc_dup", "Meta descriptions", "notice", "Duplicate meta descriptions", "The same snippet on several pages gives no reason to pick one.", "Write a separate one for each important page.", false, false},
	{"desc_multi", "Meta descriptions", "notice", "More than one meta description", "Usually two plugins are both adding one.", "Turn one of them off.", false, false},
	{"desc_long", "Meta descriptions", "notice", "Meta description over 160 characters", "The end is likely to be cut off.", "Put the main point first.", true, false},
	{"desc_short", "Meta descriptions", "notice", "Meta description under 70 characters", "There is room for a better reason to click.", "Add an offer, a detail or a call to action.", true, false},

	{"h1_missing", "Headings", "warning", "Missing H1", "The main heading tells visitors and Google what the page is about.", "Add one clear H1 that matches the topic.", false, false},
	{"h1_dup", "Headings", "notice", "Same H1 on several pages", "The pages may be competing for the same search.", "Make each H1 specific to its page.", false, false},
	{"h1_multi", "Headings", "notice", "More than one H1", "Google accepts this, but one main heading is clearer.", "Turn the extra H1s into H2s. Check whether the logo is an H1.", true, false},
	{"h1_long", "Headings", "notice", "H1 over 70 characters", "Long headings are hard to scan.", "Shorten it and move the detail into the first paragraph.", true, false},
	{"h2_missing", "Headings", "notice", "No H2 on a long page", "Readers have nothing to scan.", "Split the page into sections with H2 headings.", true, false},

	{"thin", "Content", "warning", "Little text (under 300 words)", "Short pages often do not answer the search. Google has no minimum word count, so judge each one.", "Add what a visitor still needs, merge it into a fuller page, or leave it if it already does its job.", true, false},
	{"content_dup", "Content", "warning", "Pages with identical text", "Google shows one copy and ignores the rest.", "Keep one and redirect the others, or rewrite them.", false, false},
	{"template", "Content", "warning", "Many short pages with the same headings", "Five or more pages share one set of headings and little text. City and service pages built this way can look like doorway pages.", "Add real local detail to each: jobs done there, photos, prices, reviews. Merge the ones with nothing to add.", false, false},
	{"low_ratio", "Content", "notice", "Text under 10% of the HTML", "This is not a ranking factor. It can hint at a heavy page builder.", "Nothing to do unless the page is also slow.", true, false},
	{"meta_keywords", "Content", "notice", "Meta keywords tag in use", "Google ignores it, and it shows competitors your keywords.", "Remove it in the SEO plugin settings.", false, false},

	{"img_alt", "Images", "warning", "Images with no alt attribute", "Screen readers cannot describe them, and Google Images has less to go on.", "Describe each useful image in a few words. Decorative images can have an empty alt.", false, false},
	{"img_alt_long", "Images", "notice", "Alt text over 100 characters", "Long alt text is tiring to listen to and can look like keyword stuffing.", "Cut it to one short description.", true, false},
	{"img_broken", "Images", "error", "Broken images", "Visitors see an empty box.", "Upload the image again or remove it from the page.", false, false},
	{"img_huge", "Images", "warning", "Very heavy images (over 500 KB)", "One of these can weigh more than the rest of the page together.", "Fix these first: resize to the size shown, then save as WebP at about 75 to 80 quality.", true, false},
	{"img_big", "Images", "notice", "Images from 100 to 500 KB", "Heavy images slow the page, mostly on phones. Some large photos are fine at this size.", "Resize to the size shown, then save as WebP. Start with the largest.", true, false},
	{"img_dim", "Images", "notice", "Images without width and height", "The page can jump while it loads, which hurts the layout shift score.", "Add width and height to the image tag. Skip this if the size is already reserved in CSS.", false, false},

	{"canon_missing", "Canonicals", "notice", "Missing canonical", "Google chooses the main version itself when copies exist.", "Let your SEO plugin add a canonical pointing at the page itself.", false, false},
	{"canon_multi", "Canonicals", "warning", "Conflicting canonicals", "With two different answers, Google may ignore both.", "Keep one. Usually the theme and a plugin both add it.", false, false},
	{"canon_other", "Canonicals", "notice", "Canonical points to another page", "You are asking Google to index the other page instead.", "Right for copies and filters. Fix it if this page should rank itself.", false, false},
	{"canon_bad", "Canonicals", "error", "Canonical points to a broken, redirected or noindex page", "You are sending Google to a page it cannot use.", "Point it at a live, indexable page.", false, false},

	{"noindex", "Directives", "notice", "Noindex pages", "These pages are kept out of Google. That is fine for thank-you and tag pages.", "Check that no page you want to rank is here.", false, false},
	{"nofollow", "Directives", "notice", "Nofollow on the whole page", "Links on the page pass no signals, including links to your own pages.", "Remove it unless you have a clear reason.", false, false},
	{"home_noindex", "Directives", "error", "The home page is set to noindex", "Your home page is being kept out of Google.", "Turn off noindex now. In WordPress, check Settings, Reading, 'Discourage search engines'.", false, true},

	{"lang_bad", "Hreflang", "warning", "Invalid hreflang code", "Google ignores codes it does not know, such as en-UK.", "Use a language code with an optional country code, such as en-GB.", false, false},
	{"lang_self", "Hreflang", "notice", "Hreflang without a link to itself", "Each version should list itself as well.", "Add the page's own language and address to its hreflang set.", false, false},
	{"lang_return", "Hreflang", "warning", "Hreflang without a return link", "Google ignores the pair when the other page does not link back.", "Add the matching tag on the other page.", false, false},

	{"schema_none", "Structured data", "notice", "No structured data", "Schema can earn richer results and makes the business details clear.", "Add the type that fits: LocalBusiness, Service, Product, Article or Recipe.", false, false},
	{"schema_broken", "Structured data", "error", "Broken JSON-LD", "Google cannot read the schema at all.", "Paste the page into Google's Rich Results Test and fix the mistake, often a missing comma or quote.", false, false},
	{"schema_fields", "Structured data", "warning", "Schema with missing details", "Missing fields can cost you the rich result, or leave the business details incomplete.", "Fill in the fields listed for each page.", false, false},

	{"og", "Social", "notice", "Missing Open Graph title or image", "Shared links look plain on Facebook, WhatsApp and LinkedIn.", "Set a social title and image in the SEO plugin.", false, false},
	{"twitter", "Social", "notice", "Missing X (Twitter) card", "Links shared on X may show without the large image.", "Turn on X cards in the SEO plugin.", false, false},

	{"file_broken", "Links", "error", "Broken links to files", "Visitors click a PDF or other file that is gone.", "Upload the file again or remove the link.", false, false},
	{"ext_broken", "Links", "warning", "Broken outgoing links", "Dead links make a page feel out of date.", "Replace the link with a working source or remove it.", false, false},
	{"anchor_empty", "Links", "notice", "Links with no text", "Google and screen readers cannot tell where the link goes.", "Add text, or alt text if the link is an image.", false, false},
	{"anchor_vague", "Links", "notice", "Vague link text", "'Click here' says nothing about the next page.", "Use a few words that name the page being linked.", false, false},
	{"int_nofollow", "Links", "notice", "Nofollow on internal links", "You are telling Google not to trust your own page.", "Remove nofollow from internal links, apart from login or cart links.", false, false},
	{"orphan", "Links", "warning", "Orphan pages", "The page is in the sitemap, but no crawled page leads to it from the home page. Visitors cannot find it and Google gives it less weight.", "Link to it from its category, service or a related page.", false, false},
	{"deep", "Links", "notice", "Four or more clicks from the home page", "Pages this deep are found later and crawled less.", "Link to the important ones from a hub page or the menu.", true, false},
	{"links_many", "Links", "notice", "Over 150 links on the page", "Each link gets less attention.", "Trim large menus and footers if they are not helping visitors.", true, false},

	{"sm_none", "Sitemaps and robots.txt", "warning", "No sitemap found", "A sitemap helps Google find new and deep pages.", "Turn on the sitemap in your SEO plugin and submit it in Search Console.", false, true},
	{"sm_bad", "Sitemaps and robots.txt", "warning", "Sitemap lists pages it should not", "A sitemap should list only live pages you want indexed.", "Remove broken, redirected and noindex pages from it.", false, false},
	{"robots_none", "Sitemaps and robots.txt", "notice", "No robots.txt", "Not required, but it is the usual place to point to your sitemap.", "Add a simple robots.txt with a Sitemap line.", false, true},
	{"robots_5xx", "Sitemaps and robots.txt", "error", "robots.txt returns a server error", "Google may stop crawling the whole site until this is fixed.", "Make robots.txt load normally, or return a plain 404 if you do not have one.", false, true},
	{"robots_all", "Sitemaps and robots.txt", "error", "robots.txt blocks the home page", "Google is told not to read the site.", "Remove 'Disallow: /' from the Googlebot or * section.", false, true},

	{"http_page", "Security", "error", "Pages on plain HTTP", "Browsers mark them Not secure.", "Install a certificate and redirect all pages to https.", false, false},
	{"http_open", "Security", "warning", "HTTP does not redirect to HTTPS", "The site opens on both, so there are two copies of every page.", "Add one redirect from http to https at the host or in Cloudflare.", false, true},
	{"mixed", "Security", "warning", "Insecure files on a secure page", "Browsers block or warn about files loaded over http.", "Change these addresses to https.", false, false},
	{"hsts", "Security", "notice", "No HSTS header", "Browsers are not told to always use https. This is a security step, not a ranking one.", "Turn on HSTS once every page works on https.", false, true},
	{"xcto", "Security", "notice", "No X-Content-Type-Options header", "A small protection against files being read as the wrong type.", "Send 'X-Content-Type-Options: nosniff'.", false, true},
	{"xfo", "Security", "notice", "No protection against framing", "Other sites can show yours inside a frame.", "Send 'X-Frame-Options: SAMEORIGIN' or a frame-ancestors rule.", false, true},

	{"slow", "Speed and mobile", "warning", "Slow server response (over 1.5 s)", "The server took long to start answering. This is measured from your own computer, so a server far away adds some delay.", "Turn on page caching and a CDN, then test again.", true, false},
	{"psi_low", "Speed and mobile", "warning", "Google mobile speed score under 50", "Google's own test says phones load this page slowly.", "Open the page in PageSpeed Insights and start with the largest saving it lists, usually images or unused scripts.", false, false},
	{"html_big", "Speed and mobile", "notice", "HTML over 500 KB", "Phones take longer to read a page this heavy.", "Look for a bloated page builder, inline images or a very large menu.", true, false},
	{"viewport", "Speed and mobile", "error", "No mobile viewport", "Phones show the desktop page shrunk down, and Google ranks the mobile version.", "Add <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">.", false, false},
	{"lang_attr", "Speed and mobile", "notice", "No language set on the page", "Screen readers and browsers have to guess the language.", "Add a lang attribute to the html tag, such as lang=\"en\".", false, false},
}

var vagueAnchor = regexp.MustCompile(`(?i)^(click here|click|here|read more|learn more|more|see more|view more|this|link|this page|details|continue|continue reading)[\s.…»>→]*$`)
var langRE = regexp.MustCompile(`(?i)^(x-default|[a-z]{2,3}(-[a-z]{4})?(-([a-z]{2}|[0-9]{3}))?)$`)
var badRegion = regexp.MustCompile(`(?i)(-(uk|eu)|^es-la)$`)

// Page 2 and later of a list normally repeat its title, description and H1.
var laterPage = regexp.MustCompile(`(?i)(/page/[0-9]+/?$|[?&](paged|page)=([2-9]|[1-9][0-9]+)(&|$))`)

const maxItems = 1000

func analyse(c *Crawler, opt Options, began time.Time) *Audit {
	a := &Audit{Start: c.start, Site: c.host, Options: opt, Truncated: c.trunc, Stopped: c.stopped,
		Codes: map[string]int{}, Sitemaps: c.smFiles, Outgoing: c.outgoing, ImageList: c.imgs, Speed: c.speed}
	a.Date, a.ID = began, began.UTC().Format("20060102-150405")
	a.Seconds = int(time.Since(began).Seconds())
	found := map[string][]Item{}
	add := func(rule, u, detail string, src []string) {
		it := Item{URL: u, Detail: detail}
		if len(src) > 25 {
			it.Sources, it.More = src[:25], len(src)-25
		} else {
			it.Sources = src
		}
		found[rule] = append(found[rule], it)
	}

	// Who links to what.
	in := map[string][]string{}
	for _, u := range c.order {
		seen := map[string]bool{}
		for _, l := range c.pages[u].links {
			if l.Internal && !seen[l.URL] && l.URL != u {
				seen[l.URL] = true
				in[l.URL] = append(in[l.URL], u)
			}
		}
	}
	// Clicks from the home page. A redirect costs nothing.
	if h := c.pages[c.start]; h != nil {
		h.Depth = 0
		for q := []string{c.start}; len(q) > 0; q = q[1:] {
			p := c.pages[q[0]]
			visit := func(u string, d int) {
				// Step through redirects so the page behind them gets this depth.
				for t := c.pages[u]; t != nil && t.Depth < 0; t = c.pages[t.Redirect] {
					t.Depth = d
					q = append(q, t.URL)
				}
			}
			for _, l := range p.links {
				if l.Internal {
					visit(l.URL, p.Depth+1)
				}
			}
		}
	}

	titles, descs, h1s, texts, heads := map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string][]string{}
	group := func(m map[string][]string, k, u string) { m[k] = append(m[k], u) }
	ttfb, ttfbN, jsPages := 0, 0, 0
	for _, u := range c.order {
		p := c.pages[u]
		p.InlinkCount = len(in[u])
		p.Inlinks = in[u][:min(len(in[u]), 50)]
		pu, _ := url.Parse(u)
		if p.Status > 0 {
			a.Codes[fmt.Sprintf("%dxx", p.Status/100)]++
		} else {
			a.Codes["no answer"]++
		}
		switch {
		case p.Err != "":
			add("no_answer", u, p.Err, in[u])
			continue
		case p.Status == 429 || p.Status == 503:
			a.NotJudged++
			continue
		case p.Status == 401 || p.Status == 403:
			add("access_denied", u, fmt.Sprint("Code ", p.Status), in[u])
			continue
		case p.Status >= 500:
			add("http_5xx", u, fmt.Sprint("Code ", p.Status), in[u])
			continue
		case p.Status >= 400:
			add("http_4xx", u, fmt.Sprint("Code ", p.Status), in[u])
			continue
		case p.Redirect != "":
			hops, cur, seen, loop := []string{}, p, map[string]bool{u: true}, false
			for cur != nil && cur.Redirect != "" {
				hops = append(hops, cur.Redirect)
				if seen[cur.Redirect] {
					loop = true
					break
				}
				seen[cur.Redirect] = true
				cur = c.pages[cur.Redirect]
			}
			if loop {
				add("redirect_loop", u, strings.Join(hops, " → "), in[u])
			} else if len(hops) > 1 {
				add("redirect_chain", u, fmt.Sprintf("%d hops: %s", len(hops), strings.Join(hops, " → ")), in[u])
			}
			if len(in[u]) > 0 && !loop {
				add("links_redirect", u, "Goes to "+hops[len(hops)-1], in[u])
			}
			continue
		}
		if !p.HTML || p.Status != 200 {
			continue
		}
		a.Pages++
		ttfb, ttfbN = ttfb+p.TTFB, ttfbN+1
		if p.Indexable() {
			a.Index++
		}
		if p.Words < 50 && p.scripts > 3 {
			jsPages++
		}

		// Checks for every live page.
		if pu.Scheme == "http" {
			add("http_page", u, "", nil)
		}
		if len(p.mixed) > 0 {
			add("mixed", u, p.mixed[0]+plus(len(p.mixed)-1), nil)
		}
		if p.TTFB > 1500 {
			add("slow", u, fmt.Sprintf("%.1f s", float64(p.TTFB)/1000), nil)
		}
		if p.Bytes > 500<<10 {
			add("html_big", u, fmt.Sprintf("%d KB", p.Bytes>>10), nil)
		}
		if !p.viewport {
			add("viewport", u, "", nil)
		}
		if !p.lang {
			add("lang_attr", u, "", nil)
		}
		if p.NoIndex {
			if u == c.start {
				add("home_noindex", u, "", nil)
			}
			add("noindex", u, "", nil)
		}
		if p.NoFollow {
			add("nofollow", u, "", nil)
		}
		noAlt, noDim := []string{}, []string{}
		for _, i := range p.images {
			if !i.HasAlt {
				noAlt = append(noAlt, i.URL)
			}
			if !i.HasDim && !strings.HasSuffix(strings.ToLower(i.URL), ".svg") {
				noDim = append(noDim, i.URL)
			}
		}
		if len(noAlt) > 0 {
			add("img_alt", u, noAlt[0]+plus(len(noAlt)-1), nil)
		}
		if len(noDim) > 0 {
			add("img_dim", u, noDim[0]+plus(len(noDim)-1), nil)
		}
		empty, vague, nof := []string{}, []string{}, []string{}
		for _, l := range p.links {
			if l.Text == "" {
				empty = append(empty, l.URL)
			} else if vagueAnchor.MatchString(l.Text) {
				vague = append(vague, "“"+l.Text+"” to "+l.URL)
			}
			if l.Internal && l.NoFollow && l.URL != u { // "cancel reply" links point at the page itself
				nof = append(nof, l.URL)
			}
		}
		for _, x := range []struct {
			r string
			l []string
		}{{"anchor_empty", empty}, {"anchor_vague", vague}, {"int_nofollow", nof}} {
			if len(x.l) > 0 {
				add(x.r, u, x.l[0]+plus(len(x.l)-1), nil)
			}
		}
		if len(p.links) > 150 {
			add("links_many", u, fmt.Sprintf("%d links", len(p.links)), nil)
		}
		for _, e := range p.badJSONLD {
			add("schema_broken", u, e, nil)
		}
		for _, e := range p.schemaMiss {
			add("schema_fields", u, e, nil)
		}
		// Hreflang.
		if len(p.hreflangs) > 0 {
			self := false
			for _, h := range p.hreflangs {
				if !langRE.MatchString(h.Lang) || badRegion.MatchString(h.Lang) {
					add("lang_bad", u, h.Lang, nil)
				}
				if h.URL == u {
					self = true
				} else if t := c.pages[h.URL]; t != nil && t.HTML && t.Status == 200 {
					back := false
					for _, r := range t.hreflangs {
						back = back || r.URL == u
					}
					if !back {
						add("lang_return", u, h.URL+" does not link back", nil)
					}
				}
			}
			if !self {
				add("lang_self", u, "", nil)
			}
		}
		// Canonicals.
		uniq := map[string]bool{}
		for _, k := range p.Canonicals {
			uniq[k] = true
		}
		own := true
		if len(uniq) == 0 {
			if !p.NoIndex {
				add("canon_missing", u, "", nil)
			}
		} else if len(uniq) > 1 {
			add("canon_multi", u, strings.Join(p.Canonicals, " and "), nil)
		} else if k := p.Canonicals[0]; k != u {
			own = false
			t := c.pages[k]
			switch {
			case t != nil && t.Redirect != "":
				add("canon_bad", u, k+" redirects", nil)
			case t != nil && t.Status >= 400 && t.Status != 401 && t.Status != 403 && t.Status != 429 && t.Status != 503:
				add("canon_bad", u, fmt.Sprintf("%s returns code %d", k, t.Status), nil)
			case t != nil && t.NoIndex:
				add("canon_bad", u, k+" is noindex", nil)
			default:
				add("canon_other", u, k, nil)
			}
		}
		// Address.
		if len(u) > 115 {
			add("url_long", u, fmt.Sprintf("%d characters", len(u)), nil)
		}
		if strings.ToLower(pu.Path) != pu.Path {
			add("url_upper", u, "", nil)
		}
		if strings.Contains(pu.Path, "_") {
			add("url_underscore", u, "", nil)
		}
		if pu.RawQuery != "" {
			add("url_params", u, "", nil)
		}
		if strings.ContainsFunc(pu.Path, func(r rune) bool { return r > 127 }) {
			add("url_ascii", u, "", nil)
		}
		if strings.Contains(pu.Path, "//") {
			add("url_slashes", u, "", in[u])
		}
		if p.Depth >= 4 {
			add("deep", u, fmt.Sprintf("%d clicks", p.Depth), nil)
		}
		if p.Depth < 0 && p.InSitemap && !c.trunc && p.Indexable() && own {
			add("orphan", u, "", nil)
		}

		// The rest only matters for pages meant to show in Google.
		if !p.Indexable() || !own {
			continue
		}
		first := !laterPage.MatchString(u)
		switch n := len([]rune(p.Title())); {
		case n == 0:
			add("title_missing", u, "", nil)
		default:
			if first {
				group(titles, strings.ToLower(p.Title()), u)
			}
			if len(p.Titles) > 1 {
				add("title_multi", u, strings.Join(p.Titles, " | "), nil)
			}
			if n > 60 {
				add("title_long", u, fmt.Sprintf("%d: %s", n, p.Title()), nil)
			} else if n < 30 {
				add("title_short", u, fmt.Sprintf("%d: %s", n, p.Title()), nil)
			}
		}
		if len(p.Descs) == 0 {
			add("desc_missing", u, "", nil)
		} else {
			d := p.Descs[0]
			n := len([]rune(d))
			if first {
				group(descs, strings.ToLower(d), u)
			}
			if len(p.Descs) > 1 {
				add("desc_multi", u, "", nil)
			}
			if n > 160 {
				add("desc_long", u, fmt.Sprintf("%d: %s", n, d), nil)
			} else if n < 70 {
				add("desc_short", u, fmt.Sprintf("%d: %s", n, d), nil)
			}
		}
		if len(p.H1) == 0 && p.story {
			// Web stories are slides: no H1 is normal.
		} else if len(p.H1) == 0 {
			add("h1_missing", u, "", nil)
		} else {
			if first {
				group(h1s, strings.ToLower(p.H1[0]), u)
			}
			if len(p.H1) > 1 {
				add("h1_multi", u, strings.Join(p.H1[:min(3, len(p.H1))], " | "), nil)
			}
			if len([]rune(p.H1[0])) > 70 {
				add("h1_long", u, p.H1[0], nil)
			}
		}
		if p.H2 == 0 && p.Words > 300 {
			add("h2_missing", u, fmt.Sprintf("%d words", p.Words), nil)
		}
		if p.Words < 300 && !p.story {
			add("thin", u, fmt.Sprintf("%d words", p.Words), nil)
			if p.headSig != "" {
				group(heads, p.headSig, u)
			}
		}
		if p.Words > 30 {
			group(texts, p.textHash, u)
		}
		if p.textRatio < 0.10 {
			add("low_ratio", u, fmt.Sprintf("%.1f%%", p.textRatio*100), nil)
		}
		if p.metaKeyword {
			add("meta_keywords", u, "", nil)
		}
		if len(p.Schema) == 0 && len(p.badJSONLD) == 0 {
			add("schema_none", u, "", nil)
		}
		if !p.ogTitle || !p.ogImage {
			m := []string{}
			if !p.ogTitle {
				m = append(m, "title")
			}
			if !p.ogImage {
				m = append(m, "image")
			}
			add("og", u, "Missing "+strings.Join(m, " and "), nil)
		}
		if !p.twitter {
			add("twitter", u, "", nil)
		}
	}
	dups := func(rule string, m map[string][]string, least int, label func(string) string) {
		keys := []string{}
		for k, l := range m {
			if len(l) >= least {
				keys = append(keys, k)
			}
		}
		sort.Slice(keys, func(i, j int) bool {
			if len(m[keys[i]]) != len(m[keys[j]]) {
				return len(m[keys[i]]) > len(m[keys[j]])
			}
			return keys[i] < keys[j]
		})
		for n, k := range keys {
			for _, u := range m[k] {
				add(rule, u, label(fmt.Sprintf("Group %d, %d pages", n+1, len(m[k])))+dupText(c.pages[u], rule), nil)
			}
		}
	}
	same := func(s string) string { return s }
	dups("title_dup", titles, 2, same)
	dups("desc_dup", descs, 2, same)
	dups("h1_dup", h1s, 2, same)
	dups("content_dup", texts, 2, same)
	dups("template", heads, 5, same)

	for _, u := range sortedKeys(c.blocked) {
		add("robots_blocked", u, "", in[u])
	}
	for _, r := range c.fileRes {
		if r.State == "broken" {
			add("file_broken", r.URL, resNote(r), r.Pages)
		}
	}
	for _, r := range c.outgoing {
		if r.State == "broken" {
			add("ext_broken", r.URL, resNote(r), r.Pages)
		}
	}
	sort.SliceStable(c.imgs, func(i, j int) bool { return c.imgs[i].Bytes > c.imgs[j].Bytes })
	for _, r := range c.imgs {
		if r.State == "broken" {
			add("img_broken", r.URL, resNote(r), r.Pages)
		} else if r.Bytes > 500<<10 {
			add("img_huge", r.URL, fmt.Sprintf("%d KB", r.Bytes>>10), r.Pages)
		} else if r.Bytes > 100<<10 {
			add("img_big", r.URL, fmt.Sprintf("%d KB", r.Bytes>>10), r.Pages)
		}
	}
	// Long alt text is listed once per image, with the pages that show it.
	altPages, altText, altOrder := map[string][]string{}, map[string]string{}, []string{}
	for _, u := range c.order {
		for _, i := range c.pages[u].images {
			if len([]rune(i.Alt)) <= 100 {
				continue
			}
			l := altPages[i.URL]
			if len(l) == 0 {
				altOrder, altText[i.URL] = append(altOrder, i.URL), i.Alt
			}
			if len(l) == 0 || l[len(l)-1] != u {
				altPages[i.URL] = append(l, u)
			}
		}
	}
	for _, i := range altOrder {
		add("img_alt_long", i, trunc(altText[i], 140), altPages[i])
	}
	for _, s := range c.speed {
		if s.Err == "" && s.Score < 50 {
			add("psi_low", s.URL, fmt.Sprintf("Score %d, main content after %s", s.Score, s.LCP), nil)
		}
	}
	// Site-wide.
	if len(c.smFiles) == 0 {
		add("sm_none", c.start, "", nil)
	}
	for _, u := range sortedKeys(c.sitemap) {
		p := c.pages[u]
		switch {
		case c.blocked[u]:
			add("sm_bad", u, "Blocked by robots.txt", nil)
		case p == nil || p.Err != "" || p.Status == 429 || p.Status == 503 || p.Status == 403 || p.Status == 401:
		case p.Redirect != "":
			add("sm_bad", u, "Redirects to "+p.Redirect, nil)
		case p.Status >= 400:
			add("sm_bad", u, fmt.Sprint("Code ", p.Status), nil)
		case p.NoIndex:
			add("sm_bad", u, "Noindex", nil)
		}
	}
	rb := strings.TrimSuffix(c.start, pathOf(c.start)) + "/robots.txt"
	if c.robotsSt >= 500 {
		add("robots_5xx", rb, fmt.Sprint("Code ", c.robotsSt), nil)
	} else if c.robotsSt == 404 || c.robotsSt == 410 {
		add("robots_none", rb, "", nil)
	}
	if !robotsAllowed(c.gRules, pathOf(c.start)) {
		add("robots_all", rb, "", nil)
	}
	if c.httpNote != "" {
		add("http_open", c.httpNote, "", nil)
	}
	if h := c.pages[c.start]; h != nil && h.headers != nil {
		if strings.HasPrefix(c.start, "https:") && h.headers["Strict-Transport-Security"] == "" {
			add("hsts", c.start, "", nil)
		}
		if h.headers["X-Content-Type-Options"] == "" {
			add("xcto", c.start, "", nil)
		}
		if h.headers["X-Frame-Options"] == "" && !strings.Contains(h.headers["Content-Security-Policy"], "frame-ancestors") {
			add("xfo", c.start, "", nil)
		}
	}

	for _, r := range ruleList {
		items := found[r.ID]
		if len(items) == 0 {
			continue
		}
		seen := map[string]bool{}
		for _, it := range items {
			if p := c.pages[it.URL]; p != nil && !seen[it.URL] {
				seen[it.URL] = true
				p.Issues = append(p.Issues, r.ID)
			}
			seen[it.URL] = true
		}
		is := Issue{Rule: r, Count: len(seen), Items: items[:min(len(items), maxItems)]}
		a.Issues = append(a.Issues, is)
		switch r.Level {
		case "error":
			a.Errors += is.Count
		case "warning":
			a.Warnings += is.Count
		default:
			a.Notices += is.Count
		}
	}
	rank := map[string]int{"error": 0, "warning": 1, "notice": 2}
	sort.SliceStable(a.Issues, func(i, j int) bool {
		x, y := a.Issues[i], a.Issues[j]
		if rank[x.Level] != rank[y.Level] {
			return rank[x.Level] < rank[y.Level]
		}
		return x.Count > y.Count
	})
	if ttfbN > 0 {
		a.AvgTTFB = ttfb / ttfbN
	}
	a.Score = score(a.Issues, max(a.Pages, 1))
	for _, u := range c.order {
		a.PageList = append(a.PageList, c.pages[u])
	}
	if c.stopped {
		a.Notes = append(a.Notes, "You stopped this audit early, so it covers only part of the site.")
	} else if c.trunc {
		a.Notes = append(a.Notes, "The page limit was reached before the whole site was read. Orphan pages are not reported in this case. Choose a larger size for a full picture.")
	}
	if a.NotJudged > 0 {
		a.Notes = append(a.Notes, fmt.Sprintf("%d addresses could not be checked because the server asked the crawler to slow down. They are not counted as errors.", a.NotJudged))
	}
	if jsPages > 0 && jsPages*2 >= max(a.Pages, 1) {
		a.Notes = append(a.Notes, "Most pages hold almost no text before their scripts run. This tool does not run scripts, so word counts, headings and links may be wrong for this site.")
	}
	return a
}

// score starts at 100. Each kind of problem takes points by its level and by how much
// of the site it touches. Guidelines count half, and notices can never take more than 10.
func score(issues []Issue, pages int) int {
	lost, small := 0.0, 0.0
	lim := 100.0
	for _, i := range issues {
		share := math.Min(1, float64(i.Count)/float64(pages))
		if i.SiteFix {
			share = 1
		}
		w := map[string]float64{"error": 14, "warning": 5, "notice": 1}[i.Level]
		if i.Habit {
			w /= 2
		}
		p := w * (0.3 + 0.7*math.Sqrt(share))
		if i.Level == "notice" {
			small += p
		} else {
			lost += p
		}
		if i.ID == "robots_all" || i.ID == "home_noindex" {
			lim = 30
		}
	}
	s := math.Min(lim, 100-lost-math.Min(small, 10))
	return int(math.Round(math.Max(0, s)))
}

func dupText(p *Page, rule string) string {
	switch rule {
	case "title_dup":
		return ": " + p.Title()
	case "desc_dup":
		return ": " + trunc(p.Descs[0], 100)
	case "h1_dup":
		return ": " + p.H1[0]
	}
	return ""
}
func resNote(r *Resource) string {
	if r.Note != "" {
		return strings.ToUpper(r.Note[:1]) + r.Note[1:]
	}
	return fmt.Sprint("Code ", r.Status)
}
func plus(n int) string {
	if n > 0 {
		return fmt.Sprintf(" and %d more", n)
	}
	return ""
}
func sortedKeys(m map[string]bool) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}
