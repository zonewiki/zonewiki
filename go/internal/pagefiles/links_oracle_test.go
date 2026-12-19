package pagefiles

import (
	"path/filepath"
	"strings"
	"testing"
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

func linksOracleResolveMdLink(href, source string) string {
	if HasAnyPrefix(href, "http://", "https://", "//", "/") {
		return ""
	}
	return linksOracleResolveRelativeLink(href[:len(href)-3], source)
}

func linksOracleResolveBareLink(href, source string) string {
	if HasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") {
		return ""
	}
	return linksOracleResolveRelativeLink(href, source)
}

func linksOracleLinkTarget(href, source string) (string, bool) {
	if strings.HasSuffix(href, ".md") {
		return linksOracleResolveMdLink(href, source), true
	}
	return linksOracleResolveBareLink(href, source), false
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
	linksOracleDirs = []string{"", ".", "a", "a/b", "a/", "../a", "/a", "a/../b", "x"}
	linksOracleRels = []string{"", "x", "a/x", "a/b/x", "b/x", "../x", "/x", "a", "Meeting Notes", "a//x", "./x"}
)

// Under OneStore every href answer is the old functions': a link's rel
// is LinkTarget's after the "/page/" its callers strip, an href written
// RelHref's or "/page/rel"; and the four wrappers give what they gave,
// ResolveMdLink for an href that ends in .md and ResolveBareLink for
// one that doesn't, as their callers route them (pages/repointlinks.go;
// a wikilink's answers: place's TestOneStoreWikilinksAnswerAsLinkSlug).
func TestOneStoreLinksAnswerAsBefore(t *testing.T) {
	t.Parallel()
	for _, source := range linksOracleSources {
		f, ok := place.FromPage(place.OneStore, source)
		if !ok {
			t.Fatalf("FromPage(OneStore, %q) not ok", source)
		}
		for _, href := range linksOracleHrefs {
			if strings.HasSuffix(href, ".md") {
				if got, want := ResolveMdLink(href, source), linksOracleResolveMdLink(href, source); got != want {
					t.Errorf("ResolveMdLink(%q, %q): %q; was %q", href, source, got, want)
				}
			} else if got, want := ResolveBareLink(href, source), linksOracleResolveBareLink(href, source); got != want {
				t.Errorf("ResolveBareLink(%q, %q): %q; was %q", href, source, got, want)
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
