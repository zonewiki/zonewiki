package pagefiles

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// The functions links went through before place/links.go (main
// ec4acd1c), copied as they were: the oracle OneStore is held to.

func linksOracleResolveRelativeLink(href, source string) string {
	parts := strings.Split(source, "/")
	var norm []string
	for _, part := range append(parts[:len(parts)-1:len(parts)-1], strings.Split(href, "/")...) {
		switch {
		case part == "..":
			if len(norm) > 0 {
				norm = norm[:len(norm)-1]
			}
		case part != "" && part != ".":
			norm = append(norm, part)
		}
	}
	return strings.Join(norm, "/")
}

func linksOracleLinkTarget(href, source string) (string, bool) {
	if strings.HasSuffix(href, ".md") {
		if HasAnyPrefix(href, "http://", "https://", "//", "/") {
			return "", true
		}
		return linksOracleResolveRelativeLink(href[:len(href)-3], source), true
	}
	if HasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") {
		return "", false
	}
	return linksOracleResolveRelativeLink(href, source), false
}

func linksOracleRelHref(target, dir string, md bool) string {
	start := dir
	if start == "" {
		start = "."
	}
	rel, err := filepath.Rel(start, target)
	if err != nil {
		rel = target
	} else {
		rel = filepath.ToSlash(rel)
	}
	if md {
		return rel + ".md"
	}
	return rel
}

var (
	linksOracleSources = []string{"", "p", "a/p", "a/b/p", "spaces/dev/notes/p", "spaces/~/alice/x", "a//b/p", "./a/p", "../a/p", "a/../p", "/p", "a/", "Meeting Notes/x"}
	linksOracleHrefs   = []string{"", ".", "..", "x", "x.md", "./x", "../x", "../../x.md", "../../../../x", "a/b", "a//b/./c.md", "a/../../b",
		"/page/x", "/page/a/b.md", "/page/", "/page/../x", "/x", "/x.md", "//h/x", "http://h/x.md", "https://h/x", "#top", "x#top", "mailto:a@b",
		"x:y.md", "img.png", "dir/", "_tasks/x", "Meeting Notes.md", "~/a", "..md", ".md", "x.MD", " x"}
	linksOraclePages = []string{"", "x", "/x", "idea", "Idea", "Meeting Notes", "/Meeting Notes", "spaces/~/Alice/x", "~/alice/x", "a/../b", "%%", " x ",
		"Spaces/Dev/Idea", "/spaces/dev/x", "a_b", "über", "a/b/"}
	linksOracleDirs = []string{"", ".", "a", "a/b", "a/", "../a", "/a", "a/../b", "x"}
	linksOracleRels = []string{"", "x", "a/x", "a/b/x", "b/x", "../x", "/x", "a", "Meeting Notes", "a//x", "./x"}
)

// Under OneStore every answer is the old functions': a wikilink's rel is
// LinkSlug's, an href's is LinkTarget's after the "/page/" its callers
// strip, a written link is the rel ("/"-led when written so), an href
// RelHref's or "/page/rel"; and the three wrappers give what they gave.
func TestOneStoreLinksAnswerAsBefore(t *testing.T) {
	t.Parallel()
	for _, source := range linksOracleSources {
		f, ok := place.FromPage(place.OneStore, source)
		if !ok {
			t.Fatalf("FromPage(OneStore, %q) not ok", source)
		}
		for _, href := range linksOracleHrefs {
			if got, want := ResolveRelativeLink(href, source), linksOracleResolveRelativeLink(href, source); got != want {
				t.Errorf("ResolveRelativeLink(%q, %q): %q; was %q", href, source, got, want)
			}
			gotT, gotMd := LinkTarget(href, source)
			wantT, wantMd := linksOracleLinkTarget(href, source)
			if gotT != wantT || gotMd != wantMd {
				t.Errorf("LinkTarget(%q, %q): %q, %v; was %q, %v", href, source, gotT, gotMd, wantT, wantMd)
			}
			wantForm := map[bool]place.HrefForm{true: place.RelMd, false: place.RelBare}[wantMd]
			if rest, abs := strings.CutPrefix(href, "/page/"); abs {
				wantT, wantForm = rest, place.Abs
			}
			rel, form, ok := place.ResolveHref(f, href)
			if rel != wantT || ok != (wantT != "") || ok && form != wantForm {
				t.Errorf("ResolveHref(OneStore %q, %q): %q, %v, %v; was %q, %v", source, href, rel, form, ok, wantT, wantForm)
			}
		}
		for _, page := range linksOraclePages {
			for _, isPage := range []func(string) bool{
				func(string) bool { return false }, func(string) bool { return true }, func(r string) bool { return r == page },
			} {
				want := mdtext.LinkSlug(page, isPage)
				if rel, ok := place.ResolveLink(f, page, isPage); rel != want || ok != (want != "") {
					t.Errorf("ResolveLink(OneStore %q, %q): %q, %v; was %q", source, page, rel, ok, want)
				}
			}
			for _, rel := range linksOracleRels {
				want := rel
				if mdtext.TopLink(page) {
					want = "/" + rel
				}
				if got := place.LinkFor(f, page, rel); got != want {
					t.Errorf("LinkFor(OneStore %q, %q, %q): %q; was %q", source, page, rel, got, want)
				}
			}
		}
	}
	for _, dir := range linksOracleDirs {
		f, _ := place.FromPage(place.OneStore, dir+"/x")
		for _, rel := range linksOracleRels {
			for _, md := range []bool{true, false} {
				want := linksOracleRelHref(rel, dir, md)
				if got := RelHref(rel, dir, md); got != want {
					t.Errorf("RelHref(%q, %q, %v): %q; was %q", rel, dir, md, got, want)
				}
				form := map[bool]place.HrefForm{true: place.RelMd, false: place.RelBare}[md]
				if got := place.HrefFor(f, rel, form); got != want {
					t.Errorf("HrefFor(OneStore %q, %q, %v): %q; was %q", dir+"/x", rel, form, got, want)
				}
			}
			if got := place.HrefFor(f, rel, place.Abs); got != "/page/"+rel {
				t.Errorf("HrefFor(OneStore %q, %q, Abs): %q", dir+"/x", rel, got)
			}
		}
	}
}
