package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/embeds"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// shareOpenPages: alice's shared folder main/plans, with pages hidden each
// its own way, and pages beside it.
var shareOpenPages = map[string]string{
	"main/plans/index":         "# Plans\n",
	"main/plans/next":          "# Next\n",
	"main/plans/sub/deep":      "# Deep\n",
	"main/plans/tagged":        "---\ntags: [x, NoShare]\n---\n# Tagged\n",
	"main/plans/marked":        "\ufeff---\ntags: noshare\n---\n# Marked\n",
	"main/plans/lined":         "\n---\ntags: noshare\n---\n# Lined\n",
	"main/plans/signed":        "---\ntags: \"#noshare\"\n---\n# Signed\n",
	"main/plans/hidden/secret": "# Secret\n",
	"main/plans/agents":        "# Guide\n",
	"main/plans/sub/claude":    "# Guide\n",
	"main/plans-b/other":       "# Other\n",
	"main/plans":               "# The page beside the folder\n",
	"main/bare/one":            "# One\n",
	"main/bare/two":            "# Two\n",
	"main/shut/index":          "---\ntags: noshare\n---\n# Shut\n",
	"main/shut/open":           "# Open\n",
	"main/dark/a":              "---\ntags: noshare\n---\n# A\n",
	"main/dark/agents":         "# Guide\n",
	"main/tagged":              "---\ntags: noshare\n---\n# Tagged\n",
	"main/secret/x":            "# X\n",
	"main/wiki-guide":          "# Guide\n",
	"~/alice/home/mine":        "# Mine\n",
}

// shareOpenSettled: alice a user of cn, main/plans/hidden/ and #noshare not for
// sharing.
func shareOpenSettled(t *testing.T, cn *Pages) {
	t.Helper()
	accesstest.Users(t, cn.Access, "alice")
	cn.Current.Store(noshareSwapTo(cn, []string{"main/secret/", "main/plans/hidden/"}, "noshare"))
}

func shareOpenWiki(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	shareOpenSettled(t, cn)
	for slug, text := range shareOpenPages {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", text)
	}
	return cn
}

func shareOpenLink(t *testing.T, cn *Pages, target string, folder bool) (token string) {
	t.Helper()
	token, _, err := cn.MakeShare(access.AsUser("alice"), target, folder, 7)
	if err != nil {
		t.Fatalf("a link to %s: %v", target, err)
	}
	return token
}

// shareOpenRests: what o lists, by its addresses.
func shareOpenRests(o *OpenedShare) []string {
	rests := []string{}
	for _, e := range o.Entries {
		rests = append(rests, e.Rest)
	}
	return rests
}

// A link shows its page, or the pages for sharing below its folder, each by
// the very name the store has; whatever else is asked for has one answer.
func TestWhatAShareLinkReaches(t *testing.T) {
	t.Parallel()
	cn := shareOpenWiki(t)
	for _, c := range []struct {
		target string
		folder bool
		shows  map[string]string // rest: the page shown, "" the list alone
		lists  []string
		none   []string
	}{
		{"main/plans/next", false, map[string]string{"": "main/plans/next"}, nil,
			[]string{"index", "next", "/", ".", "../index", "main/plans/next"}},
		{"main/plans", false, map[string]string{"": "main/plans"}, nil, []string{"next", "index"}},
		{"main/tagged", false, nil, nil, []string{""}},
		{"main/secret/x", false, nil, nil, []string{""}},
		{"main/plans/marked", false, nil, nil, []string{""}},
		{"main/never", false, nil, nil, []string{""}},
		{"main/plans", true, map[string]string{"": "main/plans/index", "index": "main/plans/index", "next": "main/plans/next", "sub/deep": "main/plans/sub/deep"},
			[]string{"index", "next", "sub/deep"},
			[]string{"tagged", "marked", "lined", "signed", "hidden/secret", "hidden", "agents", "AGENTS", "sub/claude", "never", "sub", "sub/", "Next", "NEXT", "next.md", "next/",
				"/next", "./next", "sub/../next", "../plans/next", "../plans-b/other", "..", "../wiki-guide", "sub//deep", "sub%2Fdeep", "next\x00",
				"main/plans/next", "../../~/alice/home/mine"}},
		{"main/bare", true, map[string]string{"": "", "one": "main/bare/one"}, []string{"one", "two"}, []string{"index"}},
		{"main/shut", true, map[string]string{"": "", "open": "main/shut/open"}, []string{"open"}, []string{"index"}},
		{"main/dark", true, nil, nil, []string{"", "a", "agents"}},
		{"main/gone", true, nil, nil, []string{"", "x"}},
	} {
		token := shareOpenLink(t, cn, c.target, c.folder)
		for rest, want := range c.shows {
			o, err := cn.OpenShare(context.Background(), token, rest, "wiki")
			if err != nil {
				t.Errorf("%s at %q: %v", c.target, rest, err)
				continue
			}
			lists := []string{}
			if rest == "" && c.folder {
				lists = c.lists
			}
			if o.Rel != want || o.Place != place.Everyone() || o.Folder != c.folder || o.ID == "" || o.Until.IsZero() || !slices.Equal(shareOpenRests(o), lists) || !o.Holds() {
				t.Errorf("%s at %q: shows %+v, holds %v; want the page %q and the list %q", c.target, rest, o, o.Holds(), want, lists)
			}
		}
		for _, rest := range c.none {
			if o, err := cn.OpenShare(context.Background(), token, rest, "wiki"); !errors.Is(err, access.ErrNoShare) || o != nil {
				t.Errorf("%s at %q: %+v, %v; want ErrNoShare", c.target, rest, o, err)
			}
		}
	}
	if _, err := cn.OpenShare(context.Background(), "wrong", "", "wiki"); !errors.Is(err, access.ErrNoShare) {
		t.Errorf("a wrong token: %v", err)
	}
}

// What the render and the file route ask of an opened link: which pages it
// reaches, and where each opens below its address.
func TestAnOpenedShareTellsItsPages(t *testing.T) {
	t.Parallel()
	cn := shareOpenWiki(t)
	for _, c := range []struct {
		target string
		folder bool
		rests  map[string]string
		none   []string
	}{
		{"main/plans/next", false, map[string]string{"main/plans/next": ""}, []string{"main/plans/index", "next", ""}},
		{"main/plans", true, map[string]string{"main/plans/next": "next", "main/plans/sub/deep": "sub/deep", "main/plans/index": "index"},
			[]string{"main/plans", "main/plans/tagged", "main/plans/marked", "main/plans/agents", "main/plans/hidden/secret", "main/plans-b/other", "next", ""}},
	} {
		o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, c.target, c.folder), "", "wiki")
		if err != nil {
			t.Fatal(err)
		}
		for rel, want := range c.rests {
			if rest, ok := o.RestOf(rel); !ok || rest != want || !o.Reaches(rel) {
				t.Errorf("%s: %s opens at %q, %v; want %q", c.target, rel, rest, ok, want)
			}
		}
		for _, rel := range c.none {
			if rest, ok := o.RestOf(rel); ok || rest != "" || o.Reaches(rel) {
				t.Errorf("%s reaches %q, at %q", c.target, rel, rest)
			}
		}
	}
	// On another page of the folder too, whose own text alone is read: the
	// pages it links to are asked one by one, each as the list has it.
	next, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, "main/plans", true), "next", "wiki")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"main/plans/tagged", "main/plans/marked", "main/plans/lined", "main/plans/signed"} {
		if next.Reaches(slug) {
			t.Errorf("a link on another page to %s, not for sharing, stays", slug)
		}
	}
	for _, slug := range []string{"main/plans/agents", "main/plans/hidden/secret", "main/plans/never", "main/plans/sub", "main/plans/sub/", "main/plans/./next", "main/plans/next.md",
		"main/plans", "main/plans-b/other", "main/bare/one", "main/plans/../bare/one", "~/alice/home/mine", "next", ""} {
		if rest, ok := next.RestOf(slug); ok || rest != "" {
			t.Errorf("another page reaches %q, at %q", slug, rest)
		}
	}
	if rest, ok := next.RestOf("main/plans/sub/deep"); !ok || rest != "sub/deep" {
		t.Errorf("another page's link to a page in reach opens at %q, %v", rest, ok)
	}
	// A folder in it that can't be read takes its own pages out, no others.
	accesstest.LockFolder(t, cn.Access, "main/plans/sub", 0)
	o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, "main/plans", true), "", "wiki")
	if err != nil || !slices.Equal(shareOpenRests(o), []string{"index", "next"}) || o.Reaches("main/plans/sub/deep") {
		t.Errorf("with a folder locked: %+v, %v", o, err)
	}
}

// A link's page is asked by its own place and name, whatever the file of the
// links says it leads to.
func TestAShareLinkLeadsIntoNoOtherPlace(t *testing.T) {
	t.Parallel()
	cn := shareOpenWiki(t)
	token := shareOpenLink(t, cn, "main/plans/next", false)
	path := cn.StatePath("share-links")
	was := plaintest.FileText(t, path)
	for _, c := range []struct{ target, folder string }{
		{"~/alice/home/mine", "false"}, {"~/alice/home", "true"}, {"main", "true"}, {"main/wiki-guide", "false"}, {"main/plans/agents", "false"},
		{"main/plans/sub/../next", "false"}, {"main/plans/next.md", "false"}, {"wiki-guide", "false"},
	} {
		text := strings.Replace(was, `"main/plans/next"`, `"`+c.target+`"`, 1)
		if c.folder == "true" {
			text = strings.Replace(text, `"folder": false`, `"folder": true`, 1)
		}
		if text == was || c.folder == "true" && !strings.Contains(text, `"folder": true`) {
			t.Fatal("the file wasn't changed: the test asks nothing")
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if o, err := cn.OpenShare(context.Background(), token, "", "wiki"); !errors.Is(err, access.ErrNoShare) {
			t.Errorf("a link to %s: %+v, %v", c.target, o, err)
		}
	}
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	if p, ok := cn.SharePlace("dev/x", false); !ok || p == place.Everyone() {
		t.Fatal("dev is no space to share from: the test asks nothing")
	}
	for _, slug := range []string{"~/alice/home/mine", "dev/x", "main/wiki-guide", "ghost"} {
		if cn.shareShows(place.Everyone(), slug) {
			t.Errorf("a link into the main space shows %s", slug)
		}
	}
	if !cn.shareShows(place.Everyone(), "main/plans/next") {
		t.Error("main/plans/next isn't shown")
	}
}

// An answer made is sent only while the link is still the one opened and its
// page still in reach.
func TestAnOpenedShareHoldsNoLongerThanItsLink(t *testing.T) {
	t.Parallel()
	for what, change := range map[string]func(t *testing.T, cn *Pages, id string){
		"revoked": func(t *testing.T, cn *Pages, id string) {
			if _, err := cn.RevokeShare(id, func(access.ShareLink) bool { return true }); err != nil {
				t.Fatal(err)
			}
		},
		"on its way elsewhere": func(t *testing.T, cn *Pages, _ string) {
			if lifted, err := cn.LiftShares(nil, "main/plans", nil); err != nil || len(lifted) != 1 {
				t.Fatal(lifted, err)
			}
		},
		"to another folder": func(t *testing.T, cn *Pages, id string) {
			lifted, err := cn.LiftShares(nil, "main/plans", nil)
			if err == nil {
				err = cn.PlaceShares(lifted, map[string]string{id: "main/bare"})
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		"ended":           func(t *testing.T, cn *Pages, _ string) { clock(t, cn, time.Now().Add(8*24*time.Hour)) },
		"its maker gone":  func(t *testing.T, cn *Pages, _ string) { accesstest.Users(t, cn.Access, "bob") },
		"the page tagged": func(t *testing.T, cn *Pages, _ string) { shareOpenSay(t, cn, "---\ntags: noshare\n---\n# Next\n") },
		"the page gone": func(t *testing.T, cn *Pages, _ string) {
			accesstest.ByHand(t, cn.Access, "main/plans/next.md", nil)
		},
		"its folder hidden": func(_ *testing.T, cn *Pages, _ string) {
			cn.Current.Store(noshareSwapTo(cn, []string{"main/plans/"}))
		},
		"the links unreadable": func(t *testing.T, cn *Pages, _ string) {
			if err := os.WriteFile(cn.StatePath("share-links"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := shareOpenWiki(t)
			o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, "main/plans", true), "next", "wiki")
			if err != nil || !o.Holds() {
				t.Fatalf("%+v, %v", o, err)
			}
			change(t, cn, o.ID)
			if o.Holds() {
				t.Error("holds still")
			}
		})
	}
}

// A folder's list made is sent only while each page on it is still in reach.
func TestAnOpenedFolderHoldsNoLongerThanItsList(t *testing.T) {
	t.Parallel()
	hide := func(folder string) func(*testing.T, *Pages) {
		return func(_ *testing.T, cn *Pages) { cn.Current.Store(noshareSwapTo(cn, []string{folder}, "noshare")) }
	}
	say := func(rel string, text *string) func(*testing.T, *Pages) {
		return func(t *testing.T, cn *Pages) { accesstest.ByHand(t, cn.Access, rel, text) }
	}
	tagged, more := "---\ntags: noshare\n---\n# Secret\n", "# More\n"
	for what, c := range map[string]struct {
		target string
		change func(*testing.T, *Pages)
		holds  bool
	}{
		"its folder hidden, no index":  {"main/bare", hide("main/bare/"), false},
		"a folder in it hidden":        {"main/plans", hide("main/plans/sub/"), false},
		"a page of the list tagged":    {"main/bare", say("main/bare/two.md", &tagged), false},
		"a page of the list gone":      {"main/bare", say("main/bare/two.md", nil), false},
		"its folder no longer read":    {"main/bare", func(t *testing.T, cn *Pages) { accesstest.LockFolder(t, cn.Access, "main/bare", 0) }, false},
		"a page of the list changed":   {"main/bare", say("main/bare/two.md", &more), true},
		"a page come that isn't on it": {"main/bare", say("main/bare/three.md", &more), true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := shareOpenWiki(t)
			o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, c.target, true), "", "wiki")
			if err != nil || !o.Holds() {
				t.Fatalf("%+v, %v", o, err)
			}
			c.change(t, cn)
			if got := o.Holds(); got != c.holds {
				t.Errorf("holds %v, want %v", got, c.holds)
			}
		})
	}
}

// shareOpenPut: the wiki's pages, by slug, with these texts, by hand.
func shareOpenPut(t *testing.T, cn *Pages, texts map[string]string) {
	t.Helper()
	for slug, text := range texts {
		accesstest.ByHand(t, cn.Access, slug+".md", &text)
	}
}

// What a link shows is each page's own words, made fit for strangers from
// where that page is: a page the link doesn't reach isn't named, whether it
// is there or not, and one it reaches is.
func TestAnOpenedShareSaysNothingOfWhatItDoesNotReach(t *testing.T) {
	t.Parallel()
	cn := shareOpenWiki(t)
	cn.Kinds = embeds.Of(shareKind{tasksyntax.TasksRE})
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	const x = "(another page)"
	names := "[[plans/next]] [[plans/tagged]] [[plans/never]] [[/dev/plans/next]] http://wiki.example/page/main/plans/tagged [[tasks: list=acme]]"
	said := "next " + x + " " + x + " " + x + " " + x + " (a task)"
	text := "---\ntags: [acme]\ntldr: T " + names + "\nsources:\n  - S " + names + "\n---\n# H " + names + "\n\nB " + names + " <!-- acme -->\n"
	marked := strings.Replace(said, "next", "[[plans/next|next]]", 1)
	alone := strings.Replace(said, "next", x, 1)
	shareOpenPut(t, cn, map[string]string{"main/plans/index": text, "main/plans/sub/deep": text, "dev/plans/index": text, "dev/plans/next": "no heading\n", "main/bare/one": "# O [[bare/two]]\n"})
	shown := func(plain, marked string) OpenedShare {
		return OpenedShare{Title: "H " + plain, Tldr: "T " + plain, Text: "# H " + marked + "\n\nB " + marked + " \n", Sources: []string{"S " + marked}}
	}
	// In the space dev every bare link leads into dev, and so does [[/dev/plans/next]].
	inDev := "next " + x + " " + x + " next " + x + " (a task)"
	markedInDev := "[[plans/next|next]] " + x + " " + x + " [[/dev/plans/next|next]] " + x + " (a task)"
	for _, c := range []struct {
		target, rest string
		folder       bool
		want         OpenedShare
	}{
		{"main/plans", "", true, func() OpenedShare {
			o := shown(said, marked)
			o.Entries = []ShareEntry{{"index", "H " + said}, {"next", "Next"}, {"sub/deep", "H " + said}}
			return o
		}()},
		{"main/plans", "sub/deep", true, shown(said, marked)},
		{"main/plans/sub/deep", "", false, shown(alone, alone)}, // its folder's other pages aren't the link's
		{"dev/plans", "index", true, shown(inDev, markedInDev)},
		{"dev/plans", "next", true, OpenedShare{Title: "Next", Text: "no heading\n"}},
		{"main/bare", "", true, OpenedShare{Entries: []ShareEntry{{"one", "O two"}, {"two", "Two"}}}}, // no page shown, only the list
	} {
		o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, c.target, c.folder), c.rest, "Wiki.Example")
		if err != nil {
			t.Errorf("%s at %q: %v", c.target, c.rest, err)
			continue
		}
		got := OpenedShare{Title: o.Title, Tldr: o.Tldr, Text: o.Text, Sources: o.Sources, Entries: o.Entries}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s at %q:\n got %+v\nwant %+v", c.target, c.rest, got, c.want)
		}
	}
}

// An answer that may name another page of the folder is sent only while that
// page is in reach too, whether the text names it or the render asked of it.
func TestAnOpenedShareHoldsNoLongerThanWhatItNames(t *testing.T) {
	t.Parallel()
	const tag = "---\ntags: noshare\n---\n"
	tagged := tag + "# Deep\n"
	for what, c := range map[string]struct {
		text  string
		ask   func(o *OpenedShare)
		holds bool
	}{
		"named by the text":     {"# Next\n[[plans/sub/deep]]\n", nil, false},
		"named by the title":    {"# On [[plans/sub/deep]]\n", nil, false},
		"named by the tldr":     {"---\ntldr: \"[[plans/sub/deep]]\"\n---\n# Next\n", nil, false},
		"asked of":              {"# Next\n", func(o *OpenedShare) { o.Reaches("main/plans/sub/deep") }, false},
		"its address asked":     {"# Next\n", func(o *OpenedShare) { o.RestOf("main/plans/sub/deep") }, false},
		"named by nothing":      {"# Next\n[[plans/index]]\n", nil, true},
		"another one it denied": {"# Next\n[[plans/tagged]]\n", func(o *OpenedShare) { o.Reaches("main/plans/tagged") }, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := shareOpenWiki(t)
			shareOpenSay(t, cn, c.text)
			o, err := cn.OpenShare(context.Background(), shareOpenLink(t, cn, "main/plans", true), "next", "wiki")
			if err != nil {
				t.Fatal(err)
			}
			if c.ask != nil {
				c.ask(o)
			}
			if !o.Holds() {
				t.Fatal("holds not, and nothing changed")
			}
			for how, by := range map[string]*string{"tagged": &tagged, "gone": nil} {
				accesstest.ByHand(t, cn.Access, "main/plans/sub/deep.md", by)
				if got := o.Holds(); got != c.holds {
					t.Errorf("%s: holds %v, want %v", how, got, c.holds)
				}
			}
		})
	}
}

// shareOpenSay: main/plans/next says text, by hand.
func shareOpenSay(t *testing.T, cn *Pages, text string) {
	t.Helper()
	accesstest.ByHand(t, cn.Access, "main/plans/next.md", &text)
}

// Links, or a shared folder, that can't be read are no "no such link": it
// couldn't be told, for any token, and for any name below the folder, in reach
// or not. A folder in it that can't be is out of reach, and the log says why.
func TestAShareThatCannotBeToldIsNoMissingOne(t *testing.T) {
	plaintest.Alone(t)
	cn := shareOpenWiki(t)
	token := shareOpenLink(t, cn, "main/plans", true)
	accesstest.LockFolder(t, cn.Access, "main/plans/sub", 0)
	for rest, says := range map[string]string{"sub/deep": "main/plans/sub/deep", "sub/never": "main/plans/sub/never", "never": "", "tagged": "", strings.Repeat("a", 300): ""} {
		logged := plaintest.StderrOf(t, func() {
			if o, err := cn.OpenShare(context.Background(), token, rest, "wiki"); !errors.Is(err, access.ErrNoShare) {
				t.Errorf("%.20s, a folder in the shared one unreadable: %+v, %v", rest, o, err)
			}
		})
		if (logged != "") != (says != "") || !strings.Contains(logged, says) {
			t.Errorf("%.20s: logged %q", rest, logged)
		}
	}
	// Said once while it lasts, cut short, without the link's address.
	logged := func(rest string) string {
		return plaintest.StderrOf(t, func() { _, _ = cn.OpenShare(context.Background(), token, rest, "wiki") })
	}
	long := "sub/" + token + "/" + strings.Repeat("a/", 100_000) + "a"
	if says := logged(long); !strings.Contains(says, "main/plans/sub/") || !strings.Contains(says, "permission denied") || strings.Contains(says, token[:16]) || len(says) > 600 {
		t.Errorf("a long name with the link's token logs %d bytes: %.700q", len(says), says)
	}
	if again := logged(long); again != "" {
		t.Errorf("asked again, it logs again: %.700q", again)
	}
	logged("") // its list leaves the unreadable folder out: that is no answer
	if again := logged(long); again != "" {
		t.Errorf("asked after the folder's start, it logs again: %.700q", again)
	}
	accesstest.LockFolder(t, cn.Access, "main/plans/sub", 0o777)
	logged("") // the whole folder is read
	accesstest.LockFolder(t, cn.Access, "main/plans/sub", 0)
	if says := logged(long); says == "" {
		t.Error("locked again after it could be read, nothing is logged")
	}
	folder := filepath.Join(cn.Cfg.Data, "main/plans")
	for _, name := range []string{"loop", "loop.md"} { // links to themselves
		if err := os.Symlink(name, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"", "next", "index", "tagged", "never", "hidden/secret", "sub/deep", "sub/never", "loop", "loop/x", "agents", "Next", "next.md", "../plans-b/other", "/", strings.Repeat("a", 300), strings.Repeat("a/", 100_000) + "a"}
	const missing, untold = "missing", "can't be told"
	answers := func(state string, want func(rest string) string) {
		t.Helper()
		plaintest.StderrOf(t, func() {
			for _, rest := range names {
				o, err := cn.OpenShare(context.Background(), token, rest, "wiki")
				got := untold
				if errors.Is(err, access.ErrNoShare) {
					got = missing
				} else if err == nil {
					got = o.Rel
				}
				if got != want(rest) {
					t.Errorf("%s, %.20q: %q, want %q (%.200v)", state, rest, got, want(rest), err)
				}
			}
		})
	}
	// but: what want says of all names other than the start and the two in reach.
	but := func(start, index, next, others string) func(string) string {
		return func(rest string) string {
			if says, ok := map[string]string{"": start, "index": index, "next": next}[rest]; ok {
				return says
			}
			return others
		}
	}
	answers("a folder in it locked", but("main/plans/index", "main/plans/index", "main/plans/next", missing))
	accesstest.LockFolder(t, cn.Access, "main/plans", 0o311)
	answers("entered, not listed", but(untold, "main/plans/index", "main/plans/next", missing))
	accesstest.LockFolder(t, cn.Access, "main/plans", 0o444)
	answers("listed, not entered", but(untold, untold, untold, untold))
	accesstest.LockFolder(t, cn.Access, "main/plans", 0o777)
	index := filepath.Join(folder, "index.md")
	if err := errors.Join(os.Remove(index), os.Symlink("index.md", index)); err != nil {
		t.Fatal(err)
	}
	answers("its index a link to itself", but("", missing, "main/plans/next", missing))
	accesstest.LockFolder(t, cn.Access, "main/plans", 0)
	gone, leave := context.WithCancel(context.Background())
	leave()
	for _, rest := range names {
		if o, err := cn.OpenShare(context.Background(), token, rest, "wiki"); o != nil || err == nil || errors.Is(err, access.ErrNoShare) {
			t.Errorf("%.20s, the shared folder unreadable: %+v, %v", rest, o, err)
		}
		if logged := plaintest.StderrOf(t, func() {
			if o, err := cn.OpenShare(gone, token, rest, "wiki"); o != nil || !errors.Is(err, context.Canceled) {
				t.Errorf("%.20s, its caller gone: %+v, %v", rest, o, err)
			}
		}); logged != "" && rest != "" { // the store logs its own listing at the start
			t.Errorf("%.20s, its caller gone: logged %q", rest, logged)
		}
	}
	links, err := os.ReadFile(cn.StatePath("share-links"))
	if err != nil {
		t.Fatal(err)
	}
	accesstest.LockFolder(t, cn.Access, "main/plans", 0o777)
	for _, c := range []struct {
		state, file, token string
		told               bool
		lines              int
	}{
		{"damaged", "{", token, false, 1},
		{"damaged, a wrong token", "{", "wrong", false, 0}, // said once while it lasts
		{"mended", string(links), "wrong", true, 0},
		{"damaged again", "{", "wrong", false, 1},
		{"damaged still", "{", token, false, 0},
	} {
		if err := os.WriteFile(cn.StatePath("share-links"), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		logged := plaintest.StderrOf(t, func() {
			if o, err := cn.OpenShare(context.Background(), c.token, "", "wiki"); o != nil || err == nil || errors.Is(err, access.ErrNoShare) != c.told {
				t.Errorf("the links' file %s: %+v, %v", c.state, o, err)
			}
		})
		if n := strings.Count(logged, "a share link can't be looked up"); n != c.lines {
			t.Errorf("the links' file %s: logged %d times, want %d: %q", c.state, n, c.lines, logged)
		}
	}
}

// A page the store can't read is out of the link's reach, as one not there;
// a folder it can't list is an error.
func TestAShareOfWhatTheStoreCannotReadOnSQLite(t *testing.T) {
	cn, fail := x3FailingWiki(t, "", nil)
	shareOpenSettled(t, cn)
	for _, slug := range []string{"index", "next", "other"} {
		text := "# P\n"
		accesstest.ByHand(t, cn.Access, "main/plans/"+slug+".md", &text)
	}
	folder, page := shareOpenLink(t, cn, "main/plans", true), shareOpenLink(t, cn, "main/plans/next", false)
	for _, word := range []string{"Stat main/plans/next", "Read main/plans/next"} {
		*fail = word
		for token, rest := range map[string]string{folder: "next", page: ""} {
			if o, err := cn.OpenShare(context.Background(), token, rest, "wiki"); !errors.Is(err, access.ErrNoShare) {
				t.Errorf("%s: %+v, %v", word, o, err)
			}
		}
		o, err := cn.OpenShare(context.Background(), folder, "", "wiki")
		if err != nil || !slices.Equal(shareOpenRests(o), []string{"index", "other"}) || o.Reaches("main/plans/next") {
			t.Errorf("%s: the folder shows %+v, %v", word, o, err)
		}
	}
	*fail = "Names"
	if o, err := cn.OpenShare(context.Background(), folder, "", "wiki"); err == nil || errors.Is(err, access.ErrNoShare) {
		t.Errorf("a folder that can't be listed: %+v, %v", o, err)
	}
	// One page of it, and so each of its files, doesn't cost the listing.
	if o, err := cn.OpenShare(context.Background(), folder, "next", "wiki"); err != nil || o.Rel != "main/plans/next" || !o.Reaches("main/plans/other") || !o.Holds() {
		t.Errorf("a page of a folder lists it: %+v, %v", o, err)
	}
	if o, err := cn.OpenShare(context.Background(), page, "", "wiki"); err != nil || o.Rel != "main/plans/next" {
		t.Errorf("a page's link lists nothing: %+v, %v", o, err)
	}
}

// shareOpenDuring: a store that runs *during, once, before it reads a page.
type shareOpenDuring struct {
	storage.Store
	during *func()
}

func (d shareOpenDuring) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if f := *d.during; f != nil {
		*d.during = nil
		f()
	}
	return d.Store.Read(ctx, slug)
}

// What changes between the look at a page and the reading of its text: the
// very text read is asked for its tags, and settings put in effect meanwhile
// have all asked again, by Holds too.
func TestAShareIsJudgedAsItIsReadOnSQLite(t *testing.T) {
	during := new(func())
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return shareOpenDuring{Store: s, during: during} })
	shareOpenSettled(t, cn)
	settings := cn.Settings()
	shareOpenSay(t, cn, "# Next\n")
	page, folder := shareOpenLink(t, cn, "main/plans/next", false), shareOpenLink(t, cn, "main/plans", true)
	for what, change := range map[string]func(){
		"saved with a secret and its tag": func() { shareOpenSay(t, cn, "---\ntags: noshare\n---\n# Secret\n") },
		"its folder no longer for sharing": func() {
			cn.Current.Store(noshareSwapTo(cn, []string{"main/plans/"}, "noshare"))
		},
		"its maker gone": func() {
			s := noshareSwapTo(cn, nil, "noshare")
			s.Users = nil
			cn.Current.Store(s)
		},
	} {
		for token, rest := range map[string]string{page: "", folder: "next"} {
			cn.Current.Store(settings)
			shareOpenSay(t, cn, "# Next\n")
			if _, err := cn.OpenShare(context.Background(), token, "", "wiki"); err != nil { // its tags are kept from here on: the next Read is the text's
				t.Fatal(err)
			}
			*during = change
			o, err := cn.OpenShare(context.Background(), token, "", "wiki")
			if *during != nil {
				t.Fatal("no page was read: the test asks nothing")
			}
			if !errors.Is(err, access.ErrNoShare) {
				t.Errorf("%s: %+v, %v", what, o, err)
			}
			cn.Current.Store(settings)
			shareOpenSay(t, cn, "# Next\n")
			if o, err = cn.OpenShare(context.Background(), token, rest, "wiki"); err != nil {
				t.Fatal(err)
			}
			*during = change
			if o.Holds() || *during != nil {
				t.Errorf("%s while Holds asks at %q: holds still, or no page was read", what, rest)
			}
		}
	}
}

// A page of the folder tagged while the folder's texts are read: no title and
// no text read before it names it, and the index isn't shown from a text read
// before its own tag.
func TestAShareNamesNoPageTaggedWhileItIsReadOnSQLite(t *testing.T) {
	during := new(func())
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return shareOpenDuring{Store: s, during: during} })
	shareOpenSettled(t, cn)
	token := shareOpenLink(t, cn, "main/plans", true)
	const tag = "---\ntags: noshare\n---\n"
	index, first := ShareEntry{"index", "Plans"}, ShareEntry{"first", "On (another page)"}
	for _, c := range []struct {
		tagged  string
		reads   int // done before the change: the index's text is the first
		text    string
		entries []ShareEntry
	}{
		{"main/plans/next", 0, "# Plans\n(another page)\n", []ShareEntry{first, index}},
		{"main/plans/next", 2, "# Plans\n(another page)\n", []ShareEntry{first, index}},
		{"main/plans/index", 1, "", []ShareEntry{{"first", "On next"}, {"next", "Next"}}},
	} {
		shareOpenPut(t, cn, map[string]string{"main/plans/index": "# Plans\n[[plans/next]]\n", "main/plans/first": "# On [[plans/next]]\n", "main/plans/next": "# Next\n"})
		if _, err := cn.OpenShare(context.Background(), token, "", "wiki"); err != nil { // the tags are kept: each Read from here on is a text's
			t.Fatal(err)
		}
		left := c.reads
		var step func()
		step = func() {
			if left--; left >= 0 {
				*during = step
				return
			}
			shareOpenPut(t, cn, map[string]string{c.tagged: tag + "# Secret\n"})
		}
		*during = step
		o, err := cn.OpenShare(context.Background(), token, "", "wiki")
		if err != nil || *during != nil {
			t.Fatalf("%s tagged after %d reads: %v, or too few reads", c.tagged, c.reads, err)
		}
		if o.Text != c.text || (o.Rel == "") != (c.text == "") || (o.Title == "") != (c.text == "") || !slices.Equal(o.Entries, c.entries) || !o.Holds() {
			t.Errorf("%s tagged after %d reads: %+v, holds %v; want the text %q and %+v", c.tagged, c.reads, o, o.Holds(), c.text, c.entries)
		}
	}
}

// A request that ends while its pages are read has no answer: what wasn't
// read for it isn't told as not there.
func TestAShareWhoseRequestEndsWhileItIsReadOnSQLite(t *testing.T) {
	during := new(func())
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return shareOpenDuring{Store: s, during: during} })
	shareOpenSettled(t, cn)
	shareOpenSay(t, cn, "# Next\n")
	for _, token := range []string{shareOpenLink(t, cn, "main/plans/next", false), shareOpenLink(t, cn, "main/plans", true)} {
		if _, err := cn.OpenShare(context.Background(), token, "", "wiki"); err != nil {
			t.Fatal(err)
		}
		ctx, end := context.WithCancel(context.Background())
		*during = end
		if o, err := cn.OpenShare(ctx, token, "", "wiki"); o != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("%+v, %v; want the request's end", o, err)
		}
	}
	// While the folder's tags are read, of which there are more.
	token, text := shareOpenLink(t, cn, "main/plans", true), "# Changed\n"
	shareOpenPut(t, cn, map[string]string{"main/plans/index": text, "main/plans/next": text, "main/plans/sub/deep": text})
	ctx, end := context.WithCancel(context.Background())
	more := false
	*during = func() { end(); *during = func() { more = true } }
	if o, err := cn.OpenShare(ctx, token, "", "wiki"); o != nil || !errors.Is(err, context.Canceled) || more || *during == nil {
		t.Errorf("%+v, %v, read on: %v; want the request's end", o, err, more)
	}
}

// Every name the wiki answers at is handed on, for its own addresses in a
// text to be told from another site's.
func TestAnOpenedShareKnowsTheWikisHosts(t *testing.T) {
	t.Parallel()
	cn := shareOpenWiki(t)
	token := shareOpenLink(t, cn, "main/plans/next", false)
	local := []string{"127.0.0.1", "[::1]", "localhost"}
	for _, c := range []struct {
		base, host string
		hosts      []string
		want       []string
	}{
		{"", "Wiki.Lan:5080", nil, []string{"wiki.lan:5080"}},
		{"https://Wiki.example:8443/zone", "10.0.0.2", []string{"a.example", "b.example"}, []string{"10.0.0.2", "a.example", "b.example", "wiki.example:8443"}},
		{"wiki.example/zone", "", nil, []string{"wiki.example"}},
		{"", "localhost", nil, nil},
	} {
		s := noshareSwapTo(cn, nil)
		s.BaseURL, s.Hosts = c.base, map[string]bool{}
		for _, h := range c.hosts {
			s.Hosts[h] = true
		}
		cn.Current.Store(s)
		o, err := cn.OpenShare(context.Background(), token, "", c.host)
		if err != nil {
			t.Fatal(err)
		}
		want := slices.Sorted(slices.Values(append(slices.Clone(c.want), local...)))
		if !slices.Equal(o.Hosts, want) {
			t.Errorf("base-url %q, hosts %q, asked at %q: %q, want %q", c.base, c.hosts, c.host, o.Hosts, want)
		}
	}
}
