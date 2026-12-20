package main

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"
)

const blockPost = `<!-- wp:paragraph -->
<p>First line with a <a href="/a/">link</a> &amp; more.</p>
<!-- /wp:paragraph -->

<!-- wp:heading -->
<h2 class="wp-block-heading">Shades</h2>
<!-- /wp:heading -->

<!-- wp:quote -->
<blockquote class="wp-block-quote"><!-- wp:paragraph --><p>Someone said this.</p><!-- /wp:paragraph --></blockquote>
<!-- /wp:quote -->

[recipe id="4"]

<!-- wp:paragraph {"align":"center"} -->
<p class="has-text-align-center">Last line $1 stays.</p>
<!-- /wp:paragraph -->`

func TestArticleEdits(t *testing.T) {
	s := segments(blockPost)
	if len(s) != 3 || s[0].Text != "First line with a [link](/a/) & more." || s[1].Tag != "h2" || s[2].Text != "Last line $1 stays." {
		t.Fatalf("segments: %+v", s)
	}
	e := checkEdits(blockPost, []Edit{{N: 1, Do: "replace", New: "No link now."}, {N: 1, Do: "after", New: "## Q <b>\n\nText with **bold** and [x](javascript:alert(1)).\n\n- one\n- two"},
		{N: 3, Do: "replace", New: "New <script>x</script> $1 end."}, {N: 3, Do: "replace", New: "Twice"}, {N: 9, Do: "replace", New: "x"}, {N: 2, Do: "delete", New: "x"}})
	if len(e) != 2 {
		t.Fatalf("edits kept: %+v", e)
	}
	out, err := applyEdits(blockPost, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`<a href="/a/">link</a>`, "Q &lt;b&gt;</h2>", "<strong>bold</strong>", "<!-- wp:list -->", `[recipe id="4"]`, `<p class="has-text-align-center">New &lt;script&gt;x&lt;/script&gt; $1 end.</p>`, "Someone said this."} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in\n%s", w, out)
		}
	}
	if strings.Contains(out, `href="javascript`) || strings.Contains(out, "<script") {
		t.Error("unsafe code got in")
	}
	if strings.Index(out, "Q &lt;b") > strings.Index(out, ">Shades<") {
		t.Error("the new text is in the wrong place")
	}
	e[0].Off, e[1].Off = true, true
	if _, err := applyEdits(blockPost, e); err == nil {
		t.Error("nothing ticked must not be sent")
	}
	if _, err := applyEdits("<p>Other text here now.</p>", []Edit{{N: 1, Do: "replace", New: "x", Old: "Before"}}); err == nil {
		t.Error("a changed page must be refused")
	}
	old := "Plain first paragraph of words.\n\n<h2>Head</h2>\nSecond one has words too.\n\n[gallery ids=\"1\"]\n\n<img src=x>"
	if s := segments(old); len(s) != 2 || s[0].Text != "Plain first paragraph of words." || s[1].Tag != "h2" {
		t.Errorf("old style post: %+v", s)
	}
}

func TestReadArticleAndCopies(t *testing.T) {
	a, err := parseArticle(`<html><head><title>T &amp; U</title><meta name="Description" content="D"></head><body><nav><p>Menu words that are long enough to count here</p></nav><article><h1>Head</h1><div class="entry-content"><p>One two three four <a href="/x">five</a> six seven.</p><script>bad()</script><div class="sharedaddy share"><p>Share this now please</p></div><h3>Sub</h3><ol><li>A b</li><li>C d</li></ol></div></article></body></html>`, "https://e.com/p")
	if err != nil || a.Title != "T & U" || a.Desc != "D" || a.H1 != "Head" || a.Text != "One two three four [five](https://e.com/x) six seven.\n\n### Sub\n\n1. A b\n\n2. C d" && a.Text != "One two three four [five](https://e.com/x) six seven.\n\n### Sub\n\n1. A b\n2. C d" {
		t.Errorf("%v %+v", err, a)
	}
	p, c := copied("The quick brown fox jumps over the lazy dog today. Here is a sentence that nobody else has ever put down.", map[string]string{"u": "Yes, the quick brown fox jumps over the lazy dog today, again."})
	if len(c) != 1 || p < 40 || p > 60 {
		t.Errorf("copies: %d %+v", p, c)
	}
	if p, c := copied("Nothing here was ever written anywhere else by anyone.", map[string]string{"u": "Other words."}); p != 100 || c == nil {
		t.Error("an original text must give an empty list: ", p, c)
	}
}

func TestClaudeRows(t *testing.T) {
	c := tabCols()
	for k, n := range map[string]int{"keywords": 13, "map": 14, "briefs": 14, "tasks": 10, "forum": 11, "found": 11, "compback": 10, "plan": 6, "gscq": 6} {
		if len(c[k]) != n {
			t.Errorf("%s has %d columns, want %d", k, len(c[k]), n)
		}
	}
	if r, err := cleanRow(c["keywords"], M{"keyword": "a", "volume": "1,200", "id": "x"}); err != nil || r["volume"] != 1200.0 || r["id"] != nil {
		t.Error(r, err)
	}
	for _, bad := range []M{{"nope": "x"}, {"volume": "lots"}, {"keyword": 4.0}, {}} {
		if _, err := cleanRow(c["keywords"], bad); err == nil {
			t.Error("accepted ", bad)
		}
	}
	if _, err := cleanRow(c["tasks"], M{"stage": "later"}); err == nil {
		t.Error("accepted a stage that does not exist")
	}
}

func TestNearestAndSites(t *testing.T) {
	l := []*Page{{URL: "https://e.com/blog/blue-nail-ideas/"}, {URL: "https://e.com/recipes/blue-cheese/"}}
	if b, s := nearest("https://e.com/blue-nail-designs/", l); len(b) != 2 || b[0] != l[0] || s < 0.5 {
		t.Error("nearest ", b, s)
	}
	for u, w := range map[string]bool{"https://www.e.com/x": true, "https://e.com.evil.com/": false, "javascript:alert(1)": false, "//e.com": false, "https://e.com@evil.com/": false} {
		if sameSite(u, "https://e.com") != w {
			t.Error("sameSite ", u)
		}
	}
	if matchSite([]Choice{{ID: "http://e.com/"}, {ID: "https://e.com/"}, {ID: "sc-domain:x.com"}}, "https://www.e.com") != "https://e.com/" || matchSite([]Choice{{ID: "sc-domain:e.com"}}, "https://blog.e.com") != "sc-domain:e.com" {
		t.Error("wrong Search Console property")
	}
}

func TestKeysAndFiles(t *testing.T) {
	d := t.TempDir()
	k := openSecrets(d)
	if err := k.editSite("ab12", func(c *SiteConn) { c.WPPass = "p" }); err != nil {
		t.Fatal(err)
	}
	if openSecrets(d).site("ab12").WPPass != "p" {
		t.Error("keys were not kept")
	}
	os.WriteFile(k.path, []byte("broken"), 0o600)
	if n := openSecrets(d); !n.lost || n.V.AI == nil {
		t.Error("a damaged key file must be reported, not crash")
	}
	b := pluginZip()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 1 || z.File[0].Name != "seo-desk-connector/seo-desk-connector.php" {
		t.Error("plugin file ", err)
	}
}
