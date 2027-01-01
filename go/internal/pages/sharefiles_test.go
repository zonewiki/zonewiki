package pages

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
)

// shareFilesPut: files by hand, by rel, each with its rel as its text.
func shareFilesPut(t *testing.T, cn *Pages, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		accesstest.ByHand(t, cn.Access, rel, &rel)
	}
}

// shareFilesOpen: what the link of token shows at rest, asked of wiki.example.
func shareFilesOpen(t *testing.T, cn *Pages, token, rest string) *OpenedShare {
	t.Helper()
	o, err := cn.OpenShare(context.Background(), token, rest, "wiki.example")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// shareFilesAll: the render's part here: a page shows all it links to.
func shareFilesAll(string, []string, map[string]place.Place) bool { return true }

// A shared page shows the files that its text and sources, as strangers read
// them, link to in its own space's uploads, where they are there and for
// sharing; OpenFile opens these and no other.
func TestASharedPageShowsItsOwnFilesAlone(t *testing.T) {
	plaintest.Alone(t)
	cn := shareOpenWiki(t)
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	shareFilesPut(t, cn, "main/_assets/a.png", "main/_assets/two words.png", "main/_assets/plain.md", "main/_assets/unlinked.png",
		"dev/_assets/a.png", "dev/_assets/dev.png", "~/alice/home/_assets/mine.png", "main/_tasks/files/f4ee/_assets/task.png", "main/_assets/folder.png/x", "main/secret.txt")
	ignored := "_assets/plain.md\n" // is a file like any other, as at its own address
	accesstest.ByHand(t, cn.Access, "main/.gitignore", &ignored)
	tagged := "---\ntags: noshare\n---\n# T\n"
	accesstest.ByHand(t, cn.Access, "main/_assets/tagged.md", &tagged)
	accesstest.ByHand(t, cn.Access, "main/_assets/tagged.MD", &tagged)
	if err := os.Symlink("a.png", filepath.Join(cn.Cfg.Data, "main/_assets/link.png")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ text, shows string }{
		{"![x](../_assets/a.png)", "a.png"},
		{"![x](/_assets/a.png) [y](/uploads/main/a.png?v=1#p)", "a.png"},
		{"![x](https://wiki.example/uploads/main/a.png)", "a.png"},
		{"![x](/_assets/two words.png)", "two words.png"},
		{"![x](/uploads/main/two words.png)", ""}, // no link of the wiki's either
		{`<img src="/uploads/main/two%20words.png">`, "two words.png"},
		{"[x](../_assets/plain.md) ![x](../_assets/a.png)", "a.png plain.md"},
		{"---\nsources:\n  - \"[x](/_assets/a.png)\"\n---\n# Next", "a.png"},
		{"---\ntldr: \"[x](/_assets/a.png)\"\n---\n# Next", ""},
		{"<!-- ![x](/_assets/a.png) -->", ""},
		{"`![x](/_assets/a.png)`\n\n```\n/_assets/a.png\n```", ""},
		{"See /uploads/main/a.png and https://wiki.example/uploads/main/a.png", ""},
		{"![x](https://other.example/uploads/main/a.png)", ""},
		{"![x](/uploads/main/never.png)", ""},
		{"![x](/uploads/main/link.png)", ""},
		{"![x](/uploads/main/folder.png)", ""},
		{"[x](/uploads/main/tagged.md) [x](/uploads/main/tagged.MD)", ""},
		{"![x](/uploads/dev/a.png) ![x](/uploads/dev/dev.png)", ""},
		{"![x](/uploads/~alice/mine.png)", ""},
		{"![x](/_tasks/files/f4ee/_assets/task.png)", ""},
		{"![x](/_tasks/files/f4ee/_assets/a.png) ![x](/uploads/_tasks/f4ee%40main/a.png)", ""}, // a name the space has too
		{"![x](/uploads/main/../secret.txt) ![x](/uploads/main/..%2fsecret.txt) ![x](../_assets/../secret.txt)", ""},
	} {
		shareOpenSay(t, cn, c.text+"\n")
		plaintest.StderrOf(t, func() {
			o := shareFilesOpen(t, cn, shareOpenLink(t, cn, "main/plans/next", false), "")
			if got := strings.Join(slices.Sorted(maps.Keys(o.Files)), " "); got != c.shows {
				t.Errorf("%s shows %q, want %q", c.text, got, c.shows)
			}
			for _, name := range []string{"a.png", "two words.png", "plain.md", "unlinked.png", "tagged.md", "link.png", "dev.png", "mine.png", "../secret.txt", ""} {
				f, err := o.OpenFile(name, shareFilesAll)
				if _, shown := o.Files[name]; !shown {
					if !errors.Is(err, access.ErrNoShare) {
						t.Errorf("%s: %q opens: %v", c.text, name, err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				text, err := io.ReadAll(f)
				if string(text) != "main/_assets/"+name || err != nil || f.Close() != nil || o.Files[name] != place.Everyone() || !o.Holds() {
					t.Errorf("%s: %q is %q, %v of %v", c.text, name, text, err, o.Files[name])
				}
			}
		})
	}
	// In a space, by its links; and none of a folder not for sharing.
	shareOpenPut(t, cn, map[string]string{"dev/x": "![x](_assets/dev.png) ![x](/uploads/main/a.png)\n"})
	if o := shareFilesOpen(t, cn, shareOpenLink(t, cn, "dev/x", false), ""); len(o.Files) != 1 || o.Files["dev.png"] == (place.Place{}) {
		t.Errorf("dev/x shows %v", o.Files)
	}
	shareOpenSay(t, cn, "![x](/_assets/a.png)\n")
	cn.Current.Store(noshareSwapTo(cn, []string{"main/_assets/"}, "noshare"))
	if o := shareFilesOpen(t, cn, shareOpenLink(t, cn, "main/plans/next", false), ""); len(o.Files) != 0 {
		t.Errorf("of a folder not for sharing: %v", o.Files)
	}
}

// A file is sent only while the page shows it still; a page, while its files
// may still be shown.
func TestASharedFileHoldsNoLongerThanItsPageShowsIt(t *testing.T) {
	t.Parallel()
	say := func(text string) func(*testing.T, *Pages) {
		return func(t *testing.T, cn *Pages) { shareOpenSay(t, cn, text) }
	}
	hand := func(rel string, text *string) func(*testing.T, *Pages) {
		return func(t *testing.T, cn *Pages) { accesstest.ByHand(t, cn.Access, rel, text) }
	}
	tagged, other := "---\ntags: noshare\n---\n", "other"
	for what, c := range map[string]struct {
		change     func(*testing.T, *Pages)
		file, page bool // which holds afterwards
	}{
		"nothing":                       {func(*testing.T, *Pages) {}, true, true},
		"the page edited around it":     {say("# New\n![x](/uploads/main/a.md)\n"), true, true},
		"the page no longer shows it":   {say("# Next\n![x](/_assets/b.png)\n"), false, true},
		"the page only names it":        {say("# Only named\n[x](/_assets/a.md)\n"), false, true}, // the render's word
		"it is in a comment":            {say("# Next\n<!-- [x](/_assets/a.md) -->\n"), false, true},
		"the page tagged":               {say(tagged + "[x](/_assets/a.md)\n"), false, false},
		"the file tagged":               {hand("main/_assets/a.md", &tagged), false, false},
		"the file gone":                 {hand("main/_assets/a.md", nil), false, false},
		"another file of the page gone": {hand("main/_assets/b.png", nil), true, false},
		"the file replaced":             {hand("main/_assets/a.md", &other), true, true},
		"its folder not for sharing": {func(_ *testing.T, cn *Pages) {
			cn.Current.Store(noshareSwapTo(cn, []string{"main/_assets/"}, "noshare"))
		}, false, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := shareOpenWiki(t)
			shareFilesPut(t, cn, "main/_assets/a.md", "main/_assets/b.png")
			shareOpenSay(t, cn, "# Next\n[x](/_assets/a.md) ![x](/_assets/b.png)\n")
			token := shareOpenLink(t, cn, "main/plans", true)
			page, file := shareFilesOpen(t, cn, token, "next"), shareFilesOpen(t, cn, token, "next")
			asked := 0
			shows := func(text string, _ []string, files map[string]place.Place) bool {
				asked++
				return files["a.md"] == place.Everyone() && !strings.Contains(text, "Only named")
			}
			if f, err := file.OpenFile("b.png", func(string, []string, map[string]place.Place) bool { return false }); !errors.Is(err, access.ErrNoShare) {
				t.Fatalf("a file the page doesn't show opens: %v, %v", f, err)
			}
			f, err := file.OpenFile("a.md", shows)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			c.change(t, cn)
			if file.Holds() != c.file || page.Holds() != c.page {
				t.Errorf("the file holds: %v, the page: %v", !c.file, page.Holds())
			}
			if what == "nothing" && asked != 1 {
				t.Errorf("a page unchanged is asked again: %d", asked)
			}
		})
	}
}

// A file the store can't open is no file to a stranger, and the log says why;
// one that has gone since isn't logged.
func TestASharedFileThatCannotBeOpened(t *testing.T) {
	plaintest.Alone(t)
	cn := shareOpenWiki(t)
	shareFilesPut(t, cn, "main/_assets/a.png", "main/_assets/b.png")
	shareOpenSay(t, cn, "![x](/_assets/a.png) ![x](/_assets/b.png)\n")
	o := shareFilesOpen(t, cn, shareOpenLink(t, cn, "main/plans/next", false), "")
	a := filepath.Join(cn.Cfg.Data, "main/_assets/a.png")
	if err := errors.Join(os.Remove(a), os.Symlink("b.png", a), os.Remove(filepath.Join(cn.Cfg.Data, "main/_assets/b.png"))); err != nil {
		t.Fatal(err)
	}
	for name, logs := range map[string]bool{"a.png": true, "b.png": false} {
		logged := plaintest.StderrOf(t, func() {
			if f, err := o.OpenFile(name, shareFilesAll); !errors.Is(err, access.ErrNoShare) {
				t.Errorf("%s: %v, %v", name, f, err)
			}
		})
		if strings.Contains(logged, name) != logs {
			t.Errorf("%s: logged %q", name, logged)
		}
	}
	// Opened in between, it is logged again when it can't be once more.
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	shareFilesPut(t, cn, "main/_assets/a.png")
	if f, err := o.OpenFile("a.png", shareFilesAll); err != nil {
		t.Errorf("a.png, mended: %v", err)
	} else {
		_ = f.Close()
	}
	if err := errors.Join(os.Remove(a), os.Symlink("b.png", a)); err != nil {
		t.Fatal(err)
	}
	if logged := plaintest.StderrOf(t, func() { _, _ = o.OpenFile("a.png", shareFilesAll) }); !strings.Contains(logged, "a.png") {
		t.Errorf("a.png, broken again: logged %q", logged)
	}
	// Said once while it lasts, a.png above already, and cut short.
	token := shareOpenLink(t, cn, "main/plans/next", false)
	shareOpenSay(t, cn, "![x](/_assets/a.png) ![x](/_assets/"+strings.Repeat("b", 3000)+".png)\n")
	for _, says := range []bool{true, false} {
		logged := plaintest.StderrOf(t, func() { shareFilesOpen(t, cn, token, "") })
		if strings.Contains(logged, "a.png") || strings.Contains(logged, "bbb") != says || len(logged) > 600 {
			t.Errorf("a look that is to be logged %v logs %d bytes: %.700q", says, len(logged), logged)
		}
	}
}
