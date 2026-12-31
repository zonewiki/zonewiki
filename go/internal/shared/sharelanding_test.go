package shared

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// shareLandingTargets: what alice shares in shareLandingWiki; a "/" at the
// end: the folder.
var shareLandingTargets = []string{"main/p", "main/q", "main/x", "main/f/", "main/f/sub/", "main/f/sub/a", "main/fx/"}

// shareLandingWiki: the pages of shareLandingTargets and pages, each
// "# <slug>\n" and in a version, x.md beside x, and alice's link to each
// target: its token by its target.
func shareLandingWiki(t *testing.T, sh *Shared, ph PagesHeld, pages ...string) map[string]string {
	t.Helper()
	storetest.GitOn(t, sh.Store)
	var files []FileLand
	for _, slug := range append([]string{"main/p", "main/q", "main/x", "main/x.md", "main/f/b", "main/f/sub/a", "main/fx/e/c"}, pages...) {
		files = append(files, FileLand{Path: shareLandingFile(sh, slug), Text: plaintest.TextPtr("# " + slug + "\n")})
	}
	if _, _, err := sh.LandFiles(ph, files, FileWrites{}, store.Landing{User: "alice", Message: "Add the pages"}); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(sh.StatePath("share-links*")); len(left) > 0 {
		t.Fatalf("a wiki without a share link has %q", left)
	}
	tokens := map[string]string{}
	for _, target := range shareLandingTargets {
		name, folder := strings.CutSuffix(target, "/")
		token, _, err := sh.MakeShare(access.AsUser("alice"), name, folder, 30)
		if err != nil {
			t.Fatalf("the link to %s: %v", target, err)
		}
		tokens[target] = token
	}
	return tokens
}

func shareLandingFile(sh *Shared, slug string) string {
	return filepath.Join(sh.Cfg.Data, filepath.FromSlash(slug)+".md")
}

// shareLandingMoves: a landing's files that move each page of moves to its
// new name, or take it away (""), each as it is now.
func shareLandingMoves(t *testing.T, sh *Shared, moves map[string]string) []FileLand {
	t.Helper()
	var files []FileLand
	for _, from := range slices.Sorted(maps.Keys(moves)) {
		at, err := sh.PageStore().Stat(context.Background(), from)
		if err != nil {
			t.Fatal(err)
		}
		if moves[from] == "" {
			files = append(files, FileLand{Path: shareLandingFile(sh, from), At: at.At})
			continue
		}
		to := shareLandingFile(sh, moves[from])
		if strings.HasSuffix(moves[from], ".txt") { // a file's name, no page's
			to = strings.TrimSuffix(to, ".md")
		}
		files = append(files, FileLand{Path: to, From: shareLandingFile(sh, from), FromAt: at.At})
	}
	return files
}

// shareLandingOpen: what the links of tokens open, by the target they were
// made for; one that opens nothing isn't among them.
func shareLandingOpen(t *testing.T, sh *Shared, tokens map[string]string) map[string]string {
	t.Helper()
	open := map[string]string{}
	for made, token := range tokens {
		l, err := sh.FindShare(token, sh.Settings())
		if errors.Is(err, access.ErrNoShare) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		open[made] = l.Target + map[bool]string{true: "/"}[l.Folder]
	}
	return open
}

// shareLandingWant: every link of shareLandingTargets as made, but for
// changed: where it leads now ("": nowhere).
func shareLandingWant(changed map[string]string) map[string]string {
	want := map[string]string{}
	for _, target := range shareLandingTargets {
		want[target] = target
	}
	for target, now := range changed {
		if want[target] = now; now == "" {
			delete(want, target)
		}
	}
	return want
}

// A link goes with its page or folder, and ends where that is taken away or
// goes where others would be read with it. At every step of the landing what
// goes has a link that opens nothing, and a start from there ends it: a stop
// leaves no link to another page.
func TestShareLinksFollowALandingOnEveryStore(t *testing.T) {
	inFolder := map[string]string{"main/f/b": "main/g/b", "main/f/sub/a": "main/g/sub/a"}
	for name, c := range map[string]struct {
		pages  []string          // there beside shareLandingWiki's
		moves  map[string]string // the landing's pages (shareLandingMoves)
		folder [2]string
		locked string            // a folder that can't be listed, on a disk
		want   map[string]string // the links that change, and to what
		lifted []string          // the links closed meanwhile, where not want's
	}{
		"a page renamed":                          {moves: map[string]string{"main/p": "main/r"}, want: map[string]string{"main/p": "main/r"}},
		"a page to a guide's name":                {moves: map[string]string{"main/p": "main/k/AGENTS"}, want: map[string]string{"main/p": ""}},
		"a page to a file's name":                 {moves: map[string]string{"main/p": "main/r.md"}, want: map[string]string{"main/p": ""}},
		"a page to a file no page":                {moves: map[string]string{"main/p": "main/r.txt"}, want: map[string]string{"main/p": ""}},
		"the last page of a folder in a full one": {moves: map[string]string{"main/f/sub/a": ""}, want: map[string]string{"main/f/sub/a": "", "main/f/sub/": ""}},
		"one of a folder's pages":                 {moves: map[string]string{"main/f/b": ""}},
		"the last page of a folder":               {moves: map[string]string{"main/fx/e/c": ""}, want: map[string]string{"main/fx/": ""}},
		"the last page of a folder moved out":     {moves: map[string]string{"main/fx/e/c": "main/c"}, want: map[string]string{"main/fx/": ""}},
		"the only page renamed in its folder":     {moves: map[string]string{"main/fx/e/c": "main/fx/d"}, lifted: []string{"main/fx/"}},
		"a page of a folder not listed whole": {locked: "main/f/unlisted", moves: map[string]string{"main/f/b": ""}, // after the page that stays
			want: map[string]string{"main/f/": ""}},
		"the only page renamed in a folder not listed whole": {locked: "main/fx/locked", moves: map[string]string{"main/fx/e/c": "main/fx/d"},
			want: map[string]string{"main/fx/": ""}},
		"a folder's pages, the folder not named": {moves: inFolder,
			want: map[string]string{"main/f/": "", "main/f/sub/": "", "main/f/sub/a": "main/g/sub/a"}},
		"a folder that leaves a shared one empty": {moves: map[string]string{"main/f/b": "", "main/f/sub/a": "main/g/a"}, folder: [2]string{"main/f/sub", "main/g"},
			want: map[string]string{"main/f/": "", "main/f/sub/": "main/g/", "main/f/sub/a": "main/g/a"}},
		"two pages, one taken away": {moves: map[string]string{"main/p": "", "main/q": "main/r"}, want: map[string]string{"main/p": "", "main/q": "main/r"}},
		"the page x.md":             {moves: map[string]string{"main/x.md": ""}, lifted: []string{"main/x"}},
		"a folder": {moves: inFolder, folder: [2]string{"main/f", "main/g"},
			want: map[string]string{"main/f/": "main/g/", "main/f/sub/": "main/g/sub/", "main/f/sub/a": "main/g/sub/a"}},
		"a folder into one with a page": {pages: []string{"main/g/z"}, moves: inFolder, folder: [2]string{"main/f", "main/g"},
			want: map[string]string{"main/f/": "", "main/f/sub/": "main/g/sub/", "main/f/sub/a": "main/g/sub/a"}},
		"a folder into one with a page below": {pages: []string{"main/g/sub/z"}, moves: inFolder, folder: [2]string{"main/f", "main/g"},
			want: map[string]string{"main/f/": "", "main/f/sub/": "", "main/f/sub/a": "main/g/sub/a"}},
		"a folder into one not listed whole": {locked: "main/g/locked", moves: inFolder, folder: [2]string{"main/f", "main/g"},
			want: map[string]string{"main/f/": "", "main/f/sub/": "main/g/sub/", "main/f/sub/a": "main/g/sub/a"}},
		"a folder a page stays in": {moves: map[string]string{"main/f/b": "main/g/b"}, folder: [2]string{"main/f", "main/g"},
			want: map[string]string{"main/f/": "main/g/", "main/f/sub/": "main/g/sub/", "main/f/sub/a": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, sh *Shared) {
				if c.locked != "" {
					storetest.OnDiskOnly(t, "a folder that can't be listed")
				}
				sh.WithPagesLocked(func(ph PagesHeld) {
					tokens := shareLandingWiki(t, sh, ph, c.pages...)
					if c.locked != "" {
						dir := filepath.Join(sh.Cfg.Data, filepath.FromSlash(c.locked))
						if err := os.MkdirAll(dir, 0o777); err != nil {
							t.Fatal(err)
						}
						modetest.Unreadable(t, dir)
					}
					closed := map[string]string{}
					for target := range c.want {
						closed[target] = ""
					}
					for _, target := range c.lifted {
						closed[target] = ""
					}
					var stops [][]byte
					sh.Steps = func(step store.Step, _ store.Landing) error {
						if got, want := shareLandingOpen(t, sh, tokens), shareLandingWant(closed); !maps.Equal(got, want) {
							t.Errorf("at the step %s the links open %q, want %q", step, got, want)
						}
						b, err := os.ReadFile(sh.StatePath("share-links"))
						stops = append(stops, b)
						return err
					}
					_, _, err := sh.LandFiles(ph, shareLandingMoves(t, sh, c.moves), FileWrites{Folder: c.folder}, store.Landing{User: "alice", Message: "Move"})
					sh.Steps = nil
					if err != nil || len(stops) == 0 {
						t.Fatalf("the landing: %v, %d steps", err, len(stops))
					}
					if got, want := shareLandingOpen(t, sh, tokens), shareLandingWant(c.want); !maps.Equal(got, want) {
						t.Errorf("the links open %q, want %q", got, want)
					}
					for i, b := range stops {
						if err := os.WriteFile(sh.StatePath("share-links"), b, 0o600); err != nil {
							t.Fatal(err)
						}
						if _, err := sh.SweepSharesAtStart(sh.Settings()); err != nil {
							t.Fatal(err)
						}
						links, err := sh.Shares()
						if got, want := shareLandingOpen(t, sh, tokens), shareLandingWant(closed); err != nil || !maps.Equal(got, want) || len(links) != len(want) {
							t.Errorf("started after a stop at step %d, %d links (%v) open %q, want %q", i, len(links), err, got, want)
						}
					}
				})
			})
		})
	}
}

// A listing that fails whole ends the folder's link as one that skips an
// entry does, though its only page is renamed in it.
func TestAShareLinkEndsWhereItsFolderCantBeListedOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, writersSQLiteOpen, "the SQLite store is in the build with the tag sqlitestore alone", wrap)
	sh := testShared(t, map[string]string{"main/index": "# Home\n"})
	accesstest.Users(t, sh.Access, "alice")
	sh.WithPagesLocked(func(ph PagesHeld) {
		tokens := shareLandingWiki(t, sh, ph)
		files := shareLandingMoves(t, sh, map[string]string{"main/fx/e/c": "main/fx/d"})
		*fail = "Names"
		_, _, err := sh.LandFiles(ph, files, FileWrites{}, store.Landing{User: "alice", Message: "Move"})
		*fail = ""
		if got, want := shareLandingOpen(t, sh, tokens), shareLandingWant(map[string]string{"main/fx/": ""}); err != nil || !maps.Equal(got, want) {
			t.Errorf("the landing: %v; the links open %q, want %q", err, got, want)
		}
	})
}

// A landing that wrote nothing gives a link back; one that went wrong after
// it wrote, or whose link was revoked or lost its maker's right meanwhile,
// leaves none that opens, and says what it said before.
func TestShareLinksAfterALandingGoneWrongOnEveryStore(t *testing.T) {
	failed := errors.New("a test's stop")
	kept := map[string]string{}
	ended := map[string]string{"main/p": "", "main/fx/": ""}
	for name, c := range map[string]struct {
		stale bool // the page was changed since it was read
		// commit: at the step before the version is made.
		commit   func(t *testing.T, sh *Shared) error
		disk     bool // git's store alone
		is       error
		want     map[string]string
		onSQLite map[string]string // where another there: its landing is whole or nothing
	}{
		"changed since it was read": {stale: true, is: storage.ErrChanged, want: kept, onSQLite: kept},
		"no version made": {commit: func(*testing.T, *Shared) error { return failed },
			is: failed, want: ended, onSQLite: kept},
		"its file taken away beside it": {commit: func(t *testing.T, sh *Shared) error { return os.Remove(shareLandingFile(sh, "main/r")) },
			disk: true, is: storage.ErrPutBack, want: ended},
		"revoked meanwhile": {commit: func(t *testing.T, sh *Shared) error {
			links, err := sh.Shares()
			i := slices.IndexFunc(links, func(l access.ShareLink) bool { return l.Target == "main/p" })
			_, rerr := sh.RevokeShare(links[i].ID, func(access.ShareLink) bool { return true })
			return errors.Join(err, rerr)
		}, want: ended, onSQLite: ended},
		"its maker made a viewer meanwhile": {commit: func(t *testing.T, sh *Shared) error {
			was := sh.Settings()
			users := maps.Clone(was.Users)
			users["alice"] = &people.User{Name: "alice", Role: people.RoleViewer}
			sh.Current.Store(was.WithUsers(users))
			t.Cleanup(func() { sh.Current.Store(was) })
			return nil
		}, want: ended, onSQLite: ended},
		"the links' lock lost meanwhile": {commit: func(t *testing.T, sh *Shared) error {
			return errors.Join(os.Remove(sh.StatePath("share-links.lock")), os.Mkdir(sh.StatePath("share-links.lock"), 0o700))
		}, want: ended, onSQLite: ended},
	} {
		t.Run(name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, sh *Shared) {
				sqlite := storetest.KeptWhole()
				if c.disk && sqlite {
					t.Skip("a file beside the store")
				}
				sh.WithPagesLocked(func(ph PagesHeld) {
					tokens := shareLandingWiki(t, sh, ph)
					was := sh.Settings()
					files := shareLandingMoves(t, sh, map[string]string{"main/p": "main/r", "main/fx/e/c": ""})
					if c.stale {
						accesstest.LandEdit(t, sh.Access, "alice", "main/p.md", "# Changed\n", false)
					}
					sh.Steps = func(step store.Step, _ store.Landing) error {
						if step != store.StepCommit || c.commit == nil {
							return nil
						}
						return c.commit(t, sh)
					}
					_, _, err := sh.LandFiles(ph, files, FileWrites{}, store.Landing{User: "alice", Message: "Move"})
					sh.Steps = nil
					if !errors.Is(err, c.is) {
						t.Errorf("the landing answers %v, want %v", err, c.is)
					}
					sh.Current.Store(was) // a right given back gives no link back
					want := c.want
					if sqlite {
						want = c.onSQLite
					}
					if got := shareLandingOpen(t, sh, tokens); !maps.Equal(got, shareLandingWant(want)) {
						t.Errorf("the links open %q, want %q", got, shareLandingWant(want))
					}
				})
			})
		})
	}
}

// What a store answers decides alone, whatever files it names: a link is
// given back only where the answer is that nothing was written and the files
// lie as they did.
func TestShareLinksEndUnlessNothingWasWritten(t *testing.T) {
	storetest.OnDiskOnly(t, "asked of no store")
	for name, c := range map[string]struct {
		err  error
		want map[string]string
	}{
		"nothing written":     {storage.ErrBusy, nil},
		"not committed":       {errors.Join(storage.ErrBusy, storage.ErrNotCommitted), map[string]string{"main/p": ""}},
		"put back by another": {errors.Join(storage.ErrChanged, storage.ErrPutBack), map[string]string{"main/p": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			sh := testShared(t, nil)
			accesstest.Users(t, sh.Access, "alice")
			sh.WithPagesLocked(func(ph PagesHeld) {
				tokens := shareLandingWiki(t, sh, ph)
				lifted, err := sh.liftShares([]storage.Write{{Rel: "main/r.md", From: "main/p.md"}}, [2]string{})
				if err != nil {
					t.Fatal(err)
				}
				sh.placeShares(lifted, storage.Landed{}, c.err)
				if got := shareLandingOpen(t, sh, tokens); !maps.Equal(got, shareLandingWant(c.want)) {
					t.Errorf("the links open %q, want %q", got, shareLandingWant(c.want))
				}
			})
		})
	}
}

// Where a link can't be taken off its page or folder first, nothing is
// deleted or moved, and the refusal says why without the server's path. An
// edit, from which no link goes, is made all the same.
func TestALandingIsRefusedWhereShareLinksCantBeLiftedOnEveryStore(t *testing.T) {
	for name, spoil := range map[string]func(sh *Shared) error{
		"a damaged file": func(sh *Shared) error { return os.WriteFile(sh.StatePath("share-links"), []byte("null"), 0o600) },
		"no file": func(sh *Shared) error {
			return errors.Join(os.Remove(sh.StatePath("share-links")), os.Mkdir(sh.StatePath("share-links"), 0o700))
		},
		"a lock that can't be taken": func(sh *Shared) error {
			return errors.Join(os.Remove(sh.StatePath("share-links.lock")), os.Mkdir(sh.StatePath("share-links.lock"), 0o700))
		},
	} {
		t.Run(name, func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, sh *Shared) {
				sh.WithPagesLocked(func(ph PagesHeld) {
					shareLandingWiki(t, sh, ph)
					if err := spoil(sh); err != nil {
						t.Fatal(err)
					}
					was, _ := os.ReadFile(sh.StatePath("share-links"))
					for what, c := range map[string]struct {
						moves  map[string]string
						folder [2]string
					}{
						"a deletion": {moves: map[string]string{"main/p": ""}},
						"a rename":   {moves: map[string]string{"main/p": "main/r"}},
						"a folder":   {moves: map[string]string{"main/f/b": "main/g/b"}, folder: [2]string{"main/f", "main/g"}},
					} {
						written, _, err := sh.LandFiles(ph, shareLandingMoves(t, sh, c.moves), FileWrites{Folder: c.folder}, store.Landing{User: "alice", Message: "Move"})
						if re, ok := refusal.RefusalOf(err); !ok || !strings.Contains(re.Error(), "share links") || strings.Contains(re.Error(), sh.Cfg.Data) || len(written) > 0 {
							t.Errorf("%s: %q, %v; want a refusal that names the share links", what, written, err)
						}
						for from, to := range c.moves {
							if accesstest.PageIfThere(t, sh.Access, from) == "" || to != "" && accesstest.PageIfThere(t, sh.Access, to) != "" {
								t.Errorf("%s: %s is gone, or %s there", what, from, to)
							}
						}
					}
					at, err := sh.PageStore().Stat(context.Background(), "main/p")
					if err != nil {
						t.Fatal(err)
					}
					edit := FileLand{Path: shareLandingFile(sh, "main/p"), Text: plaintest.TextPtr("# Edited\n"), At: at.At}
					if _, _, err := sh.LandFiles(ph, []FileLand{edit}, FileWrites{}, store.Landing{User: "alice", Message: "Edit"}); err != nil {
						t.Errorf("an edit: %v", err)
					}
					if now, _ := os.ReadFile(sh.StatePath("share-links")); string(now) != string(was) {
						t.Errorf("the links' file is %q now, was %q", now, was)
					}
				})
			})
		})
	}
}

// A landing that no link is meant by leaves the links' file as it lies, not
// written over by the same; and in a wiki without one, none is made.
func TestALandingBesideShareLinksWritesNoneOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, sh *Shared) {
		sh.WithPagesLocked(func(ph PagesHeld) {
			shareLandingWiki(t, sh, ph, "main/y", "main/z", "main/h/a", "main/f/y")
			was, err := os.Stat(sh.StatePath("share-links"))
			if err != nil {
				t.Fatal(err)
			}
			land := func(moves map[string]string, folder [2]string) {
				if _, _, err := sh.LandFiles(ph, shareLandingMoves(t, sh, moves), FileWrites{Folder: folder}, store.Landing{User: "alice", Message: "Move"}); err != nil {
					t.Fatal(err)
				}
			}
			land(map[string]string{"main/y": "main/y2", "main/z": "", "main/f/y": ""}, [2]string{}) // f, shared, keeps others
			land(map[string]string{"main/h/a": "main/h2/a"}, [2]string{"main/h", "main/h2"})
			if now, err := os.Stat(sh.StatePath("share-links")); err != nil || !os.SameFile(was, now) || !now.ModTime().Equal(was.ModTime()) {
				t.Errorf("the links' file is written: %v", err)
			}
			if _, err := sh.EndAllShares(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(sh.StatePath("share-links.lock")); err != nil {
				t.Fatal(err)
			}
			land(map[string]string{"main/p": "main/r", "main/q": ""}, [2]string{})
			land(map[string]string{"main/f/b": "main/g/b"}, [2]string{"main/f", "main/g"})
			if left, _ := filepath.Glob(sh.StatePath("share-links*")); len(left) > 0 {
				t.Errorf("without a link, %q is made", left)
			}
		})
	})
}
