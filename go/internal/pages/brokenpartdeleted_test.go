package pages

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// brokenPartOnStores: run on git and, in the build with its tag, on SQLite.
func brokenPartOnStores(t *testing.T, run func(t *testing.T)) {
	t.Run("git", run)
	t.Run("sqlite", func(t *testing.T) {
		storetest.WrapStores(t, writersSQLiteOpen, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
		run(t)
	})
}

// brokenPartGone: the slugs of the deleted pages rq is shown.
func brokenPartGone(t *testing.T, cn *Pages, rq *shared.Req) []string {
	t.Helper()
	var slugs []string
	pages, err := cn.DeletedPagesFor(rq)
	if err != nil {
		t.Errorf("%s's deleted pages: %v", rq.User.Name, err)
	}
	for _, p := range pages {
		slugs = append(slugs, p.Slug)
	}
	slices.Sort(slugs)
	return slugs
}

// On SQLite the damaged row of a removal in garden, which bob isn't in,
// read for the first time, takes nothing from his Deleted Pages; alice,
// who is in it, is refused.
func TestOnSQLiteDeletedPagesPastADamagedRemovalNotSeen(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	deletedB6Gone(t, cn, "garden/gone.md", "# Gone\n")
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE changes SET before = 'broken' WHERE rel = 'garden/gone.md' AND how = 3"); err != nil {
		t.Fatal(err)
	}
	if got, err := cn.DeletedPagesFor(&shared.Req{User: access.AsUser("alice")}); err == nil {
		t.Errorf("alice's deleted pages: %+v, no error", got)
	}
	if slugs := brokenPartGone(t, cn, &shared.Req{User: access.AsUser("bob")}); !slices.Equal(slugs, []string{"main/gone"}) {
		t.Errorf("bob's deleted pages: %q; want main/gone alone", slugs)
	}
}

// A page deleted in a private space of alice's is listed to her while the
// space is there, and to nobody once it is closed, though on SQLite her
// other spaces' past is asked with its; one in a folder not for sharing is
// listed but in sharing mode.
func TestDeletedPagesOfAClosedOrUnsharedPlaceOnSQLiteToo(t *testing.T) {
	brokenPartOnStores(t, deletedPagesOfAClosedOrUnsharedPlace)
}

func deletedPagesOfAClosedOrUnsharedPlace(t *testing.T) {
	cn := testPages(t, map[string]string{"main/index": "# M\n", "~/alice/home/index": "# A\n", "~/alice/shut/index": "# S\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "~alice/shut", "title = Shut\n")
	storetest.GitOn(t, cn.Store)
	text := "# Gone\n"
	for _, rel := range []string{"main/gone.md", "main/secret/gone.md", "~/alice/home/gone.md", "~/alice/shut/gone.md"} {
		accesstest.Land(t, cn.Access, "alice", "Create "+rel, map[string]*string{rel: &text})
		accesstest.Land(t, cn.Access, "alice", "Delete "+rel, map[string]*string{rel: nil})
	}
	alice, sharing := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("alice"), Sharing: true}
	if got := brokenPartGone(t, cn, alice); !slices.Equal(got, []string{"main/gone", "main/secret/gone", "~/alice/home/gone", "~/alice/shut/gone"}) {
		t.Fatalf("alice's deleted pages: %q", got)
	}
	if got := brokenPartGone(t, cn, sharing); !slices.Contains(got, "main/gone") || slices.Contains(got, "main/secret/gone") {
		t.Errorf("alice's deleted pages while sharing: %q; want main/gone, not main/secret/gone", got)
	}
	accesstest.WriteSpace(t, cn.Access, "~alice/shut", "title = Shut\nended = yes\n")
	if got := brokenPartGone(t, cn, alice); !slices.Equal(got, []string{"main/gone", "main/secret/gone", "~/alice/home/gone"}) {
		t.Errorf("alice's deleted pages, shut closed: %q", got)
	}
}

// brokenPartMeanwhileOnSQLite: a wiki with main/gone deleted, and land: from
// then on a commit lands as each walk of the removals ends, the first n of
// them; in garden, which bob doesn't see, as the head is the wiki's.
func brokenPartMeanwhileOnSQLite(t *testing.T) (cn *Pages, land func(n int)) {
	t.Helper()
	left, landed := 0, 0
	cn = grepSeenOnSQLite(t, func(s storage.Store) storage.Store {
		return brokenPartWalked{Store: s, walked: func() {
			if left > 0 {
				left, landed = left-1, landed+1
				if err := x4LandHand(s, "garden/new"+strings.Repeat("x", landed)+".md", "# New\n"); err != nil {
					t.Error(err)
				}
			}
		}}
	})
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	return cn, func(n int) { left = n }
}

// brokenPartMeanwhileOnGit: brokenPartMeanwhileOnSQLite's on git, the
// commits in main, by the git in PATH: two for each walk, one as it ends
// and one as that of the texts after it does.
func brokenPartMeanwhileOnGit(t *testing.T) (cn *Pages, land func(n int)) {
	t.Helper()
	cn = testPages(t, map[string]string{"main/index": "# M\n"})
	accesstest.Groups(t, cn.Access, nil, "bob")
	storetest.GitOn(t, cn.Store)
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := `#!/bin/sh
"` + real + `" "$@"; rc=$?
for a in "$@"; do
  if [ "$a" = --diff-filter=DR ] && [ -s "` + bin + `/left" ]; then
    left=$(cat "` + bin + `/left"); printf %s "${left#x}" > "` + bin + `/left"
    "` + real + `" -C "` + cn.Cfg.Data + `/main" -c user.name=x -c user.email=x@x commit -q --allow-empty -m Meanwhile >&2
  fi
done
exit $rc
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return cn, func(n int) {
		if err := os.WriteFile(filepath.Join(bin, "left"), []byte(strings.Repeat("x", 2*n)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// brokenPartWalked: a store calling walked after each walk of the removals.
type brokenPartWalked struct {
	storage.Store
	walked func()
}

func (f brokenPartWalked) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	err := f.Store.Deleted(ctx, ask, see)
	if !ask.Texts {
		f.walked()
	}
	return err
}

func (f brokenPartWalked) Close() error {
	return f.Store.(interface{ Close() error }).Close()
}

// A commit that lands while Deleted Pages is first read stops nothing: it
// is read again. Where one lands during every try it is an error, nothing
// of it kept, and the next look is whole.
func TestDeletedPagesReadAgainPastACommitMeanwhileOnSQLiteToo(t *testing.T) {
	for name, wiki := range map[string]func(*testing.T) (*Pages, func(int)){"git": brokenPartMeanwhileOnGit, "sqlite": brokenPartMeanwhileOnSQLite} {
		t.Run(name, func(t *testing.T) {
			cn, land := wiki(t)
			deletedPagesReadAgainPastACommitMeanwhile(t, cn, land)
		})
	}
}

func deletedPagesReadAgainPastACommitMeanwhile(t *testing.T, cn *Pages, land func(n int)) {
	t.Helper()
	bob := &shared.Req{User: access.AsUser("bob")}
	land(100)
	if got, err := cn.DeletedPagesFor(bob); !errors.Is(err, errDeletionsMoved) || got != nil {
		t.Errorf("overtaken each time: %+v, %v; want errDeletionsMoved", got, err)
	}
	if len(cn.deletions.stores) != 0 || len(cn.deletions.titles) != 0 {
		t.Errorf("kept of what was overtaken: %v, %v", cn.deletions.stores, cn.deletions.titles)
	}
	land(1)
	if got := brokenPartGone(t, cn, bob); !slices.Equal(got, []string{"main/gone"}) {
		t.Errorf("overtaken once: %q", got)
	}
	kept := *cn.deletions.stores["main"]
	deletedB6Gone(t, cn, "main/later.md", "# Later\n")
	land(100)
	if _, err := cn.DeletedPagesFor(bob); !errors.Is(err, errDeletionsMoved) || cn.deletions.stores["main"].head != kept.head {
		t.Errorf("overtaken each time once read: %v, the list of %s; want it kept of %s", err, cn.deletions.stores["main"].head, kept.head)
	}
	land(2)
	if got := brokenPartGone(t, cn, bob); !slices.Equal(got, []string{"main/gone", "main/later"}) {
		t.Errorf("overtaken twice: %q", got)
	}
}

// brokenPartHeadGone: a store whose Head fails with gone, once, after a
// walk of the removals, while armed.
type brokenPartHeadGone struct {
	brokenPartWalked
	fails *bool
	gone  error
}

func (f brokenPartHeadGone) Head(ctx context.Context) (storage.Version, error) {
	if *f.fails {
		*f.fails = false
		return "", f.gone
	}
	return f.brokenPartWalked.Head(ctx)
}

// A history that can't say its head once its removals are read is that
// error, never "nothing deleted": nothing of the read is kept, and the
// next look is whole.
func TestOnSQLiteDeletedPagesWhoseHeadIsGoneAfterTheReadAreAnError(t *testing.T) {
	armed, fails, gone := false, false, errors.New("the head can't be read")
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store {
		return brokenPartHeadGone{brokenPartWalked{Store: s, walked: func() { armed, fails = false, armed }}, &fails, gone}
	})
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	bob := &shared.Req{User: access.AsUser("bob")}
	armed = true
	if got, err := cn.DeletedPagesFor(bob); !errors.Is(err, gone) || got != nil {
		t.Errorf("the head gone after the read: %+v, %v; want the error", got, err)
	}
	if len(cn.deletions.stores) != 0 || len(cn.deletions.titles) != 0 {
		t.Errorf("kept of it: %v, %v", cn.deletions.stores, cn.deletions.titles)
	}
	if got := brokenPartGone(t, cn, bob); !slices.Equal(got, []string{"main/gone"}) {
		t.Errorf("the next look: %q", got)
	}
}

// What Deleted Pages keeps of a part that is none of the wiki's any more
// is dropped, and what the wiki still has stays, whoever looks.
func TestDeletedPagesDropAPartThatIsNoMoreOnSQLiteToo(t *testing.T) {
	brokenPartOnStores(t, deletedPagesDropAPartThatIsNoMore)
}

func deletedPagesDropAPartThatIsNoMore(t *testing.T) {
	cn := testPages(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	storetest.GitOn(t, cn.Store)
	deletedB6Gone(t, cn, "dev/gone.md", "# Gone\n")
	brokenPartGone(t, cn, &shared.Req{User: access.AsUser("alice")})
	cn.deletions.stores["nosuch"] = &storeDeletions{head: "x"}
	brokenPartGone(t, cn, &shared.Req{User: access.AsUser("bob")})
	if cn.deletions.stores["nosuch"] != nil || cn.deletions.stores["dev"] == nil {
		t.Errorf("kept: %v; want dev's and not nosuch's", cn.deletions.stores)
	}
}
