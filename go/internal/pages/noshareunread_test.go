package pages

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
)

// noshareUnreadAsk: whether sharing mode hides notes/plain from alice, by
// IsNoshare, HiddenPage and the folder's list; none of them where it is
// hidden and hiddenTold doesn't say that it couldn't be read, or the other
// way round.
func noshareUnreadAsk(cn *Pages) (noshare, hidden, listed bool) {
	rq := &shared.Req{User: access.AsUser("alice"), Sharing: true}
	l, _ := cn.ListFolder(rq, "main/notes", pagefiles.FolderAsk{})
	hidden, unread := cn.hiddenTold(rq, "main/notes/plain")
	if hidden != (unread != nil) { // no tag hides it
		return false, false, false
	}
	return cn.IsNoshare("main/notes/plain"), hidden, slices.Contains(pastContentSlugsOf(l), "main/notes/plain")
}

// A page whose file can't be read (its file, or its folder, unreadable)
// is not known to be for sharing: sharing mode hides it, and the failure
// is not kept, so once the file reads again the page is shown again.
func TestSharingModeHidesAPageItCantRead(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"file", "folder"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n", "main/notes/plain": "# Plain\n\nNothing secret.\n"})
			accesstest.Users(t, cn.Access, "alice")
			p := filepath.Join(cn.Cfg.Data, "main", "notes", "plain.md")
			if what == "folder" {
				p = filepath.Dir(p)
			}
			modetest.Unreadable(t, p)
			if noshare, hidden, listed := noshareUnreadAsk(cn); !noshare || !hidden || listed {
				t.Errorf("unreadable %s: noshare %v, hidden %v, listed %v", what, noshare, hidden, listed)
			}
			if err := os.Chmod(p, 0o700); err != nil {
				t.Fatal(err)
			}
			if noshare, hidden, listed := noshareUnreadAsk(cn); noshare || hidden || !listed {
				t.Errorf("readable again: noshare %v, hidden %v, listed %v (the failure kept)", noshare, hidden, listed)
			}
		})
	}
}

// FolderFound finds a folder by a page rq finds in it, by its exact name in
// its own space. Of a place whose file, or a folder in it, can't be read it
// gives an error where it finds nothing, and none in sharing mode, which hides
// such a folder as one that isn't there.
func TestFolderFoundTellsWhatCantBeToldFromNoFolder(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/alone/x": "# X\n", "main/kept/x": "---\ntags: noshare\n---\n# X\n", "main/shut/x": "# X\n", "dev/f/x": "# X\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	check := func(when string, cases ...[3]string) {
		t.Helper()
		for _, c := range cases {
			user, sharing := strings.CutSuffix(c[0], ", sharing")
			found, err := cn.FolderFound(&shared.Req{User: access.AsUser(user), Sharing: sharing}, c[1])
			got := "none"
			if err != nil {
				got = "error"
			} else if found {
				got = "found"
			}
			if got != c[2] || found && err != nil {
				t.Errorf("%s, %s, %q: %s (found %v, %v), want %s", when, c[0], c[1], got, found, err, c[2])
			}
		}
	}
	check("all read", [3]string{"alice", "main/alone", "found"}, [3]string{"alice", "dev", "found"}, [3]string{"bob", "dev", "none"}, [3]string{"alice", "main/nosuch", "none"}, [3]string{"alice", "main/alon", "none"},
		[3]string{"alice", "main/alone/", "none"}, [3]string{"alice", "Dev", "none"}, [3]string{"alice", "", "none"}, [3]string{"alice", "main/kept", "found"}, [3]string{"alice, sharing", "main/kept", "none"})
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "main", "shut"))
	check("a folder shut", [3]string{"alice", "main/alone", "found"}, [3]string{"alice", "main/shut", "error"}, [3]string{"alice", "main/nosuch", "error"},
		[3]string{"alice, sharing", "main/shut", "none"}, [3]string{"alice", "nosuch", "none"}, [3]string{"alice", "dev/nosuch", "none"})
	if err := os.WriteFile(cn.StatePath(people.SpaceFilesDir, "dev"), []byte("title = \"broken\n[\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cn.Access.TakeSpacesNow()
	check("dev's file broken", [3]string{"alice", "dev/f", "error"}, [3]string{"bob", "dev/f", "error"}, [3]string{"bob", "nosuch", "error"},
		[3]string{"alice, sharing", "dev/f", "none"}, [3]string{"alice", "main/alone", "found"})
}

// A page with no file (deleted, as Changes still names it) keeps the
// answer of a page without the noshare tag: there is nothing to read.
func TestSharingModeJudgesAPageWithNoFileByItsFolder(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n"})
	if cn.IsNoshare("main/notes/gone") {
		t.Error("a page with no file is noshare outside a noshare folder")
	}
	if !cn.IsNoshare("main/secret/gone") {
		t.Error("a page with no file in a noshare folder is shared")
	}
}

// A page whose file reads with an error even for root (with DAC_OVERRIDE,
// where the unreadable cases above skip): a folder named as the page's
// file (EISDIR). Sharing mode hides it, and again on a second ask
// (nothing kept). The file where the page's folder should be (ENOTDIR):
// TestSharingModeHidesAPagePastAFile, on either store.
func TestSharingModeHidesAPageWhoseFileIsNoFile(t *testing.T) {
	storeOnDiskOnly(t, "a folder named as a page's file")
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n"})
	accesstest.Users(t, cn.Access, "alice")
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "main", "notes", "dir.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	rq := &shared.Req{User: access.AsUser("alice"), Sharing: true}
	// A path, whose read fails.
	if cn.SafePath("main/notes/dir") == "" {
		t.Fatal("notes/dir: no path")
	}
	for range 2 {
		if !cn.IsNoshare("main/notes/dir") || !cn.HiddenPage(rq, "main/notes/dir") {
			t.Errorf("notes/dir: noshare %v, hidden %v", cn.IsNoshare("main/notes/dir"), cn.HiddenPage(rq, "main/notes/dir"))
		}
	}
	// The folder made a plain page of the same mtime: shown, so the
	// failed read was not kept for that mtime.
	dir := filepath.Join(cn.Cfg.Data, "main", "notes", "dir.md")
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("# Dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if cn.IsNoshare("main/notes/dir") || cn.HiddenPage(rq, "main/notes/dir") {
		t.Error("notes/dir readable at the same mtime: still hidden (the failure kept)")
	}
}

// TestSharingModeHidesAPageItCantRead on SQLite: a page whose text the
// store fails to read, or whose stat fails (where on disk its folder can't
// be looked into), is hidden in sharing mode, and shown again once it reads.
func TestOnSQLiteSharingModeHidesAPageItCantRead(t *testing.T) {
	for _, op := range []string{"Read", "Stat"} {
		t.Run(op, func(t *testing.T) {
			cn, fail := x3FailingWiki(t, "", nil)
			accesstest.Users(t, cn.Access, "alice")
			accesstest.Land(t, cn.Access, "alice", "Create", map[string]string{"main/notes/index.md": "# Notes\n", "main/notes/plain.md": "# Plain\n\nNothing secret.\n"})
			*fail = op + " main/notes/plain"
			if noshare, hidden, listed := noshareUnreadAsk(cn); !noshare || !hidden || listed {
				t.Errorf("%s fails: noshare %v, hidden %v, listed %v", op, noshare, hidden, listed)
			}
			*fail = ""
			if noshare, hidden, listed := noshareUnreadAsk(cn); noshare || hidden || !listed {
				t.Errorf("readable again: noshare %v, hidden %v, listed %v (the failure kept)", noshare, hidden, listed)
			}
		})
	}
}

// A page past a file (a file where the page's folder should be) is
// hidden in sharing mode, and again on a second ask (nothing kept): its
// name is no page's (PageNamed), as either store's PagePath says the file
// is on the way (SQLite's ENOTDIR since b6-8b3y).
func TestSharingModeHidesAPagePastAFile(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n"})
	accesstest.Users(t, cn.Access, "alice")
	accesstest.Land(t, cn.Access, "alice", "Add a file", map[string]string{"main/notes/file": "x"})
	rq := &shared.Req{User: access.AsUser("alice"), Sharing: true}
	for range 2 {
		if !cn.IsNoshare("main/notes/file/x") || !cn.HiddenPage(rq, "main/notes/file/x") {
			t.Errorf("notes/file/x: noshare %v, hidden %v", cn.IsNoshare("main/notes/file/x"), cn.HiddenPage(rq, "main/notes/file/x"))
		}
	}
}

func TestHiddenPageAndSharing(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/secret/x": "# X\n"}) // noshare secret/ (testPages)
	accesstest.Users(t, cn.Access, "alice")
	alice, aliceSharing := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("alice"), Sharing: true}
	if cn.HiddenPage(alice, layouttest.Own("alice", "x")) || !cn.HiddenPage(&shared.Req{User: access.AsUser("bob")}, layouttest.Own("alice", "x")) {
		t.Error("private")
	}
	if cn.HiddenPage(alice, "main/secret/x") || !cn.HiddenPage(aliceSharing, "main/secret/x") || !cn.HiddenPage(aliceSharing, layouttest.Own("bob", "x")) {
		t.Error("sharing")
	}
	if cn.HiddenPage(nil, layouttest.Own("bob", "x")) {
		t.Error("no request (Zonewiki itself) sees everything")
	}
}

// A .md file that is no page and can't be read (an uploaded one, a folder
// or a link at such a name) is hidden in sharing mode, once it reads by its
// tags; where the setting names no tag it is shown, as a page is.
func TestSharingModeHidesAFileItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "files that can't be read")
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n"})
	uploads := filepath.Join(cn.Cfg.Data, "main", "_assets")
	if err := os.MkdirAll(filepath.Join(uploads, "dir.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "plain.md"), []byte("# Plain\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("plain.md", filepath.Join(uploads, "link.md")); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]bool{"main/_assets/dir": true, "main/_assets/link": true, "main/_assets/plain": false} {
		if got := cn.IsNoshare(slug); got != want {
			t.Errorf("%s: noshare %v, want %v", slug, got, want)
		}
	}
	untagged := noshareSwapTo(cn, nil)
	if cn.noshareIn(untagged, cn.PageStore(), "main/_assets/dir") {
		t.Error("a file that can't be read is hidden where the setting names no tag")
	}
	modetest.Unreadable(t, filepath.Join(uploads, "plain.md"))
	if !cn.IsNoshare("main/_assets/plain") {
		t.Error("an unreadable file is shown")
	}
}

// A noshare tag hides its page, and a .md file that is none, however it is
// written: as the setting writes it, with its "#", as one word of a longer
// tag, and in a frontmatter that a byte order mark or empty lines stand
// before.
func TestSharingModeHidesATagHoweverItIsWritten(t *testing.T) {
	t.Parallel()
	texts := map[string]struct {
		text   string
		hidden bool
	}{
		"plain":    {"---\ntags: noshare\n---\n# P\n", true},
		"signed":   {"---\ntags: #noshare\n---\n# P\n", true},
		"quoted":   {"---\ntags: [x, \"#NoShare\"]\n---\n# P\n", true},
		"listed":   {"---\ntags:\n  - x\n  - '#noshare'\n---\n# P\n", true},
		"blanks":   {"---\ntags: [x, ' #noshare ']\n---\n# P\n", true},
		"marked":   {"\ufeff---\ntags: noshare\n---\n# P\n", true},
		"lined":    {"\n \n---\ntags: noshare\n---\n# P\n", true},
		"fed":      {"\f\n\v\u00a0\n---\ntags: noshare\n---\n# P\n", true},
		"unseenat": {"\u200b\n\u2060---\ntags: noshare\n---\n# P\n", true},
		"nulled":   {"\x00\n\u3164\ufe0f\n---\ntags: noshare\n---\n# P\n", true},
		"both":     {"\ufeff\r\n---\r\ntags: '#noshare'\r\n---\r\n# P\r\n", true},
		"remarked": {"---\ntags: [noshare] # why\n---\n# P\n", true},
		"noted":    {"---\ntags: noshare # why\n---\n# P\n", true},
		"twosigns": {"---\ntags: #x #noshare\n---\n# P\n", true},
		"open":     {"---\ntags: [noshare\n---\n# P\n", true},
		"round":    {"---\ntags: (x, noshare)\n---\n# P\n", true},
		"curly":    {"---\ntags: {noshare}\n---\n# P\n", true},
		"semi":     {"---\ntags: x;noshare\n---\n# P\n", true},
		"twice":    {"---\ntags: [\"'noshare'\", '\"x\"']\n---\n# P\n", true},
		"doubled":  {"---\ntags: ['\"noshare\"']\n---\n# P\n", true},
		"worded":   {"---\ntags: noshare policy\n---\n# P\n", true},
		"spaced":   {"---\ntags: [x, Top Secret]\n---\n# P\n", true},
		"unseen":   {"---\ntags: [x, \u200bnoshare]\n---\n# P\n", true},
		"unseenin": {"---\ntags: x #no\u00adshare\u2060\n---\n# P\n", true},
		"curled":   {"---\ntags: \u201c#noshare\u201d\n---\n# P\n", true},
		"apart":    {"---\ntags: [x, '# Top Secret']\n---\n# P\n", true},
		"accent":   {"---\ntags: prive\u0301\n---\n# P\n", true},
		"half":     {"---\ntags: [top, secret]\n---\n# P\n", false},
		"hyphened": {"---\ntags: [noshare-policy, x_noshare, noshare/x, noshare.x]\n---\n# P\n", false},
		"longer":   {"---\ntags: nosharing\n---\n# P\n", false},
		"other":    {"---\ntags: [\"#noshared\", share]\n---\n# P\n", false},
		"unclosed": {"---\ntags: noshare\n# P\n", false},
		"below":    {"# P\n\n---\ntags: noshare\n---\n", false},
	}
	cn := testPages(t, nil)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true, "top secret": true, "priv\u00e9": true}
	rq := &shared.Req{User: access.AsUser("alice"), Sharing: true}
	accesstest.Users(t, cn.Access, "alice")
	for name, c := range texts {
		accesstest.WriteOnDisk(t, cn.Access, "main/"+name+".md", c.text)
		accesstest.WriteOnDisk(t, cn.Access, "main/_assets/"+name+".md", c.text)
		for _, slug := range []string{"main/" + name, "main/_assets/" + name} {
			if got := cn.IsNoshare(slug); got != c.hidden {
				t.Errorf("%s: noshare %v, want %v", slug, got, c.hidden)
			}
		}
		if got := cn.HiddenPage(rq, "main/"+name); got != c.hidden {
			t.Errorf("%s: hidden in sharing mode %v, want %v", name, got, c.hidden)
		}
	}
}
