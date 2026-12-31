package pages

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The pages that link to a page are, whichever door lists the wiki, those
// its asker finds: none of a space they aren't in, in sharing mode none
// that isn't for sharing, never the page itself; A–Z by title.
func TestBacklinksAreThoseTheAskerFinds(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"main/a": "# A\n\n[[/main/a]]\n", "main/z": "# Early\n\n[[a]]\n", "main/b": "# late\n\n[[a]]\n",
		"main/secret/s": "# Secret\n\n[[/main/a]]\n", "~/alice/home/d": "# Diary\n\n[[/main/a]]\n", "dev/p": "# Plan\n\n[[/main/a]]\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	for name, c := range map[string]struct {
		rq   *shared.Req
		want []string
	}{
		"alice":          {&shared.Req{User: access.AsUser("alice")}, []string{"~/alice/home/d", "main/z", "main/b", "main/secret/s"}},
		"bob":            {&shared.Req{User: access.AsUser("bob")}, []string{"main/z", "main/b", "dev/p", "main/secret/s"}},
		"alice, sharing": {&shared.Req{User: access.AsUser("alice"), Sharing: true}, []string{"~/alice/home/d", "main/z", "main/b"}},
	} {
		refs, left, err := cn.Backlinks(c.rq, "main/a")
		if err != nil || left != nil {
			t.Fatal(err, left)
		}
		around, _ := cn.StatsAround(c.rq.User) // the tools' listing
		found, unread := cn.FindBacklinks(c.rq, "main/a", around)
		if unread != nil {
			t.Fatal(unread)
		}
		for door, got := range map[string][]pagefiles.PageRef{"Backlinks": refs, "FindBacklinks": found} {
			if !slices.EqualFunc(got, c.want, func(r pagefiles.PageRef, slug string) bool { return r.Slug == slug }) {
				t.Errorf("%s, %s: %v, want %q", name, door, got, c.want)
			}
		}
	}
}

// A listed page whose text can't be read may link to the page: who finds
// it is told so beside the pages found of the others, who doesn't isn't,
// nor is it said of a page gone since the listing.
func TestBacklinksSayAPageThatCouldntBeReadOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	cn := writersOnSQLiteAs(t, wrap)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	var writes []storage.Write
	for rel, text := range map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n\n[[a]]\n", "dev/p.md": "# Plan\n\n[[/main/a]]\n"} {
		writes = append(writes, storage.Write{Rel: rel, Text: &text})
	}
	accesstest.LandByHand(t, cn.Access, "bob", "", writes)
	cn.PageMetaEntryOf("main/a") // so that no read of them all fills the entries
	*fail = "Read dev/p"
	for who, told := range map[string]bool{"alice": false, "bob": true} {
		user := access.AsUser(who)
		listed, unlisted := cn.StatsAround(user)
		listed = append(listed, pagefiles.PageStat{PageFile: cn.PageFile("main/gone")})
		got, err := cn.FindBacklinks(&shared.Req{User: user}, "main/a", listed)
		if len(got) != 1 || got[0].Slug != "main/b" || (err != nil) != told || unlisted != nil {
			t.Errorf("%s: %v, %v (unlisted %q); want main/b, and an error %v", who, got, err, unlisted, told)
		}
		got, unread, err := cn.Backlinks(&shared.Req{User: user}, "main/a")
		if len(got) != 1 || got[0].Slug != "main/b" || (unread != nil) != told || err != nil {
			t.Errorf("%s, Backlinks: %v, unread %v, %v; want main/b, and unread %v", who, got, unread, err, told)
		}
		counts, unread := cn.AllBacklinkCounts(&shared.Req{User: user})
		if len(counts) != 1 || counts["main/a"] != 1 || (unread != nil) != told {
			t.Errorf("%s, AllBacklinkCounts: %v, unread %v; want main/b's link, and unread %v", who, counts, unread, told)
		}
	}
}

// On git a page whose file can't be read, and a folder that can't be gone
// into, may hold a link to the page: whoever finds what is in them is told
// so beside the others' links, also where the listing was made before
// (PageFiles), and nobody else is; nor is it said of a page's name on
// something that is no file, or once all can be read again.
func TestBacklinksSayAFileOrFolderThatCantBeRead(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has files with a mode")
	}
	cn := testPages(t, map[string]string{"main/a": "# A\n", "main/b": "# B\n\n[[a]]\n",
		"dev/p": "# Plan\n\n[[/main/a]]\n", "dev/sub/q": "# Q\n\n[[/main/a]]\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	if err := os.Symlink("loop.md", filepath.Join(cn.Cfg.Data, "main", "loop.md")); err != nil {
		t.Fatal(err)
	}
	tasks := filepath.Join(cn.Cfg.Data, "dev", "_tasks") // holds no page
	if err := os.MkdirAll(tasks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tasks, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tasks, 0o755) })
	check := func(shut string, told bool, links int) {
		t.Helper()
		for who, want := range map[string]int{"alice": 1, "bob": links} {
			for _, listed := range []bool{false, true} {
				rq := &shared.Req{User: access.AsUser(who)}
				if listed {
					rq.PageFiles(cn.Shared)
				}
				got, unread, err := cn.Backlinks(rq, "main/a")
				if err != nil || len(got) != want || (unread != nil) != (told && who == "bob") {
					t.Errorf("%q shut, %s, listed before %v: %v, unread %v, %v; want %d links", shut, who, listed, got, unread, err, want)
				}
				if counts, unread := cn.AllBacklinkCounts(rq); counts["main/a"] != want || (unread != nil) != (told && who == "bob") {
					t.Errorf("%q shut, %s, listed before %v: counts %v, unread %v; want %d links", shut, who, listed, counts, unread, want)
				}
			}
		}
	}
	for _, shut := range []string{"dev/p.md", "dev/sub"} {
		at := filepath.Join(cn.Cfg.Data, filepath.FromSlash(shut))
		clear(cn.MetaCache) // read before, the page would be known by its stamp
		if err := os.Chmod(at, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(at, 0o755) })
		if f, err := os.Open(at); err == nil {
			f.Close()
			t.Skip("a file of mode 0 is read all the same here")
		}
		check(shut, true, 2)
		if err := os.Chmod(at, 0o755); err != nil {
			t.Fatal(err)
		}
		check("", false, 3)
	}
}
