package access

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unmadeNamedAccess: a wiki in format 4 taken and scanned with no store
// made: the space ops made (its file written), the users alice and bob,
// git on. Skipped where the wiki is kept in another store.
func unmadeNamedAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "the stores of format 4 are folders on disk")
	ac := testAccess(t, nil)
	writeSpace(t, ac, "ops", "title = Ops\n")
	ac.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}}
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666))
	mustDo(t, ac.TakeFolder(ac.Cfg))
	storetest.StartUnmade(t, ac.Store, ac.Settings())
	return ac
}

// The first page of a listed space and of a listed user's home not made
// yet has a name before any write (PageNamed, SafePath and PagePathKey:
// its file, nothing there), and that file is the one the made store gives
// after the first write; reads still find nothing there. A store no list
// names (a space with no file, a user not in the settings) has none.
func TestUnmadeStoresPageNamed(t *testing.T) {
	ac := unmadeNamedAccess(t)
	ctx := context.Background()
	before := map[string]string{}
	for _, slug := range []string{"ops/p", "~/bob/home/x"} {
		p := ac.SafePath(slug)
		if !ac.PageNamed(slug) || p == "" || ac.PagePathKey(slug) != p {
			t.Errorf("%s before a write: named %v, SafePath %q, PagePathKey %q", slug, ac.PageNamed(slug), p, ac.PagePathKey(slug))
		}
		before[slug] = p
		if _, _, err := ac.wikiPages().Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%s): %v, want ErrNotExist", slug, err)
		}
		if _, err := ac.wikiPages().Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%s): %v, want ErrNotExist", slug, err)
		}
	}
	for _, slug := range []string{"junk/p", "~/carol/home/x", "~/bob/notes/x"} {
		if ac.PageNamed(slug) || ac.SafePath(slug) != "" || ac.PagePathKey(slug) != "" {
			t.Errorf("%s, no list's: named", slug)
		}
	}
	for _, slug := range []string{"ops/p", "~/bob/home/x"} {
		text := "# P\n"
		if _, err := ac.LandWrites(ctx, store.Landing{User: "alice", Message: "Write " + slug, AsksNoRoom: true,
			Writes: []storage.Write{{Rel: slug + ".md", Text: &text}}}); err != nil {
			t.Fatalf("the first write to %s: %v", slug, err)
		}
		if after := ac.SafePath(slug); after != before[slug] || after == "" {
			t.Errorf("%s: SafePath after the first write %q, before %q", slug, after, before[slug])
		}
	}
}
