package spaces

// What Delete for good… on Spaces rests on: a removed user's rows, and the
// question's sentences for each case.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// deleteRows: the removed users' rows user is shown.
func deleteRows(t *testing.T, wk *spacesTestWiki, user access.Asker) []PrivateClosed {
	t.Helper()
	rows, err := wk.RemovedPrivate(&shared.Req{User: user})
	mustDo(t, err)
	return rows
}

// A removed user's home and private spaces, open or closed, are rows of an
// admin's alone, by name and owner and nothing else; none while the user is
// there, over a lesser connection, or added again. A home of which its
// title's file alone is left, one that can't be read too, is one, and goes.
func TestARemovedUsersRowsAreAnAdminsOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, _ := deleteWiki(t, sqlite, "~alice/journal")
		spacesWriteSpace(t, wk, "~alice/open", "title = Foxglove\n")
		spacesWriteSpace(t, wk, "~alice/torn", "ended = perhaps\n")
		page := "# Mine\n"
		spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
		spacesSQLiteLand(t, wk, "bob", "~/bob/home/mine.md", &page)
		for name, text := range map[string]string{"alice": "title = Quillwort\n", "carol": "titel = Quillwort\n"} { // carol was a user, and has no store
			path := wk.StatePath(people.SpaceFilesDir, "~"+name, "home")
			mustDo(t, errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)))
		}
		wk.TakeSpacesNow()
		wk.Settings().Users["carol"] = &people.User{Name: "carol"}
		dana := access.AsUser("dana")
		readOnly, noPrivate := dana, dana
		readOnly.ReadOnly, noPrivate.NoPrivate = true, true
		if rows := deleteRows(t, wk, dana); len(rows) > 0 {
			t.Fatalf("while alice is there: %v", rows)
		}
		alice := wk.Settings().Users["alice"]
		delete(wk.Settings().Users, "alice")
		delete(wk.Settings().Users, "carol")
		mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
		want := []PrivateClosed{{"alice", ""}, {"alice", "journal"}, {"alice", "open"}, {"carol", ""}}
		if rows := deleteRows(t, wk, dana); !slices.Equal(rows, want) {
			t.Errorf("dana is shown %v, want %v", rows, want)
		}
		if rows, err := wk.RemovedPrivate(&shared.Req{User: dana, Sharing: true}); err != nil || !slices.Equal(rows, want) {
			t.Errorf("sharing, dana is shown %v (%v), want %v", rows, err, want)
		}
		for what, user := range map[string]access.Asker{"bob": access.AsUser("bob"), "read-only": readOnly, "without Private": noPrivate,
			"narrowed": dana.WithSpaces([]string{"yard"}), "visitor": access.AsUser(store.Visitor), "alice": access.AsUser("alice")} {
			if rows := deleteRows(t, wk, user); len(rows) > 0 {
				t.Errorf("%s is shown %v", what, rows)
			}
		}
		if _, err := deleteYes(t, wk, "dana", "~alice/journal", "journal"); err != nil {
			t.Fatal(err)
		}
		if _, err := deleteYes(t, wk, "dana", "~alice", "alice"); err != nil {
			t.Fatal(err)
		}
		if _, err := deleteYes(t, wk, "dana", "~carol", "carol"); err != nil {
			t.Fatal(err)
		}
		if there, err := wk.SpaceFileThere("~carol/home"); err != nil || there {
			t.Errorf("carol's title is still there: %v, %v", there, err)
		}
		if rows := deleteRows(t, wk, dana); !slices.Equal(rows, want[2:3]) {
			t.Errorf("after three deletions: %v, want %v", rows, want[2:3])
		}
		wk.Settings().Users["alice"] = alice
		if rows := deleteRows(t, wk, dana); len(rows) > 0 || wk.DeletesSpace(dana, "~alice/open") {
			t.Errorf("alice added again: %v", rows)
		}
	})
}

// An admin's row has no field for anything but the name and the owner.
func TestAnAdminsRowHoldsNameAndOwnerAlone(t *testing.T) {
	row := reflect.TypeFor[PrivateClosed]()
	if row.NumField() != 2 || row.Field(0).Name != "User" || row.Field(1).Name != "Name" {
		t.Errorf("PrivateClosed has other fields: %v", row)
	}
}

// Another spelling of a user's name is no removed user's: nothing of the
// user's is asked to be deleted under it.
func TestAUsersNameSpelledOtherwiseIsNoRemovedUser(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, _ := deleteWiki(t, sqlite, "~alice/journal")
		page := "# Mine\n"
		spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
		for _, file := range []string{"~Alice", "~ALICE", "~Alice/journal"} {
			if wk.DeletesSpace(access.AsUser("dana"), file) {
				t.Errorf("dana deletes %s", file)
			}
		}
	})
}

// The question says what holds for its case, and nothing of the others.
func TestTheQuestionBeforeADeletionOnEveryStore(t *testing.T) {
	const (
		all     = " for good? Its pages, files, tasks and their whole history are erased. This can't be undone, not even by an admin. What stays: backups of the server, exports and clones made before; mentions of it in other spaces; pages and tasks moved out of it. Pages and tasks elsewhere that show a file kept in it lose that file. Pages and tasks moved into it from another space keep their older versions in that space's history, and the files those pages show stay there too."
		made    = " Its name stays taken. The name and the log of who was in it stay on the server, where only admins can look."
		sqlites = ` A change made at once in it and in another space stays in the other's history, but says only "Change files" from then on.`
		archive = " The copy of the wiki from before its change of format may still hold its older history; whoever runs the server can delete that copy."
		removed = " Until you delete it, a user added again under the name alice gets it back."
	)
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		stays := ""
		if sqlite {
			stays = sqlites
		}
		for _, c := range []struct {
			file, user    string
			gone, archive bool
			want          string
		}{
			{"shed", "alice", false, false, "Delete The shed" + all + made + stays + " Type shed to delete it."},
			{"shed", "dana", false, true, "Delete The shed" + all + made + stays + archive + " Type shed to delete it."},
			{"~alice/journal", "alice", false, false, "Delete Quillwort" + all + stays + " Type journal to delete it."},
			{"~alice/journal", "dana", false, true, "Delete the private space journal of alice" + all + stays + archive + " Type journal to delete it."},
			{"~alice/journal", "dana", true, false, "Delete the private space journal of alice" + all + stays + removed + " Type journal to delete it."},
			{"~alice", "dana", true, true, "Delete the home of alice" + all + stays + archive + removed + " Type alice to delete it."},
		} {
			of := c.file
			if of == "~alice" {
				of = "~alice/journal"
			}
			wk, _ := deleteWiki(t, sqlite, of)
			page := "# Mine\n"
			spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
			if c.gone {
				delete(wk.Settings().Users, "alice")
			}
			if c.archive {
				mustDo(t, os.MkdirAll(wk.StatePath("archive", "before-format-4"), 0o700))
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				var ask *shared.AskError
				if _, err := wk.DeleteSpaceOp(ph, access.AsUser(c.user), c.file, "", "", deleteSearch); !errors.As(err, &ask) || ask.Text() != c.want {
					t.Errorf("%+v is asked\n%v", c, err)
				}
			})
		}
	})
}

// What was moved into a space from another one keeps its older versions in
// that one's history once the space is deleted, as the question says.
func TestWhatWasMovedInKeepsItsPastWhereItCameFromOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, folder := deleteWiki(t, sqlite, "~alice/journal")
		for _, name := range []string{"came.md", "_tasks/tasks.json"} {
			first, last := "# First of "+name+"\n", "# Last of "+name+"\n"
			spacesSQLiteLand(t, wk, "alice", "yard/"+name, &first)
			parts := [][]storage.Write{{{Rel: folder + "/" + name, Text: &last}}, {{Rel: "yard/" + name}}}
			if sqlite { // one version of both, as a move there
				parts = [][]storage.Write{slices.Concat(parts...)}
			}
			for _, writes := range parts {
				_, err := wk.LandWrites(t.Context(), store.Landing{User: "alice", Message: "Move", Writes: writes})
				mustDo(t, err)
			}
		}
		if _, err := deleteYes(t, wk, "alice", "~alice/journal", "journal"); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"came.md", "_tasks/tasks.json"} {
			found, ask := false, storage.LogAsk{In: storage.Under("yard")}
			mustDo(t, wk.HistoriesIn(ask, func(h storage.History) error {
				var versions []storage.Version
				err := h.Log(t.Context(), ask, func(c storage.Change) bool { versions = append(versions, c.ID); return true })
				for _, v := range versions {
					text, _ := h.TextAt(t.Context(), v, "yard/"+name)
					found = found || text == "# First of "+name+"\n"
				}
				return err
			}))
			if !found {
				t.Errorf("yard's history has no older version of %s", name)
			}
		}
	})
}

// A deletion that waits says so to who asks for it again and to who would
// reopen the space, as its first answer did; to anyone else there is no
// such space.
func TestADeletionThatWaitsIsToldAgainOnEveryStore(t *testing.T) {
	const waits = " is being deleted for good, which can't be undone, but a step failed: the server log says which. Zonewiki goes on with it at its next start."
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, c := range []struct {
			name, file, typed string
			gone              bool
			told              map[string]string // what the space is called to whom
		}{
			{"made", "shed", "shed", false, map[string]string{"alice": "The shed", "dana": "The shed"}},
			{"private", "~alice/journal", "journal", false, map[string]string{"alice": "Quillwort", "dana": "The private space journal of alice"}},
			{"a removed user's", "~alice/journal", "journal", true, map[string]string{"dana": "The private space journal of alice"}},
			{"a removed user's home", "~alice", "alice", true, map[string]string{"dana": "The home of alice"}},
		} {
			of := c.file
			if of == "~alice" {
				of = "~alice/journal"
			}
			wk, _ := deleteWiki(t, sqlite, of)
			page := "# Mine\n"
			spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
			if c.gone {
				delete(wk.Settings().Users, "alice")
				mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
			}
			wk.Steps = func(store.Step, store.Landing) error { return errDeleteStop }
			if _, err := deleteYes(t, wk, "dana", c.file, c.typed); err == nil || err.Error() != c.told["dana"]+waits {
				t.Fatalf("%s: %v", c.name, err)
			}
			wk.Steps = nil
			for _, user := range []string{"alice", "bob", "dana"} {
				want, reopen := refusal.ErrNotFound.Error(), refusal.ErrNotFound.Error()
				if title := c.told[user]; title != "" {
					want = title + waits
					if !c.gone {
						reopen = want
					}
				}
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := wk.DeleteSpaceOp(ph, access.AsUser(user), c.file, "", "", deleteSearch); err == nil || err.Error() != want {
						t.Errorf("%s, Delete for good by %s: %v, want %s", c.name, user, err, want)
					}
					if err := wk.RestoreSpaceOp(ph, access.AsUser(user), c.file, ""); err == nil || err.Error() != reopen {
						t.Errorf("%s, Reopen by %s: %v, want %s", c.name, user, err, reopen)
					}
				})
			}
		}
	})
}

// With the list of the repositories unreadable no home is there to delete,
// as whether the wiki keeps one can't be told: neither its row nor its
// deletion asked for, and the log says why each time, of whom an admin
// asks for alone. A removed user's private space shows as before.
func TestARemovedUsersHomeThatCantBeToldIsLoggedOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, _ := deleteWiki(t, sqlite, "~alice/journal")
		page := "# Mine\n"
		spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
		list := wk.StatePath(store.ReposListName)
		mustDo(t, os.RemoveAll(list))
		mustDo(t, os.Mkdir(list, 0o700))
		const why = "whether the space ~alice is there to delete for good can't be told: "
		asked := func(user string, want []PrivateClosed) (rows, deletion string) {
			rows = plaintest.StderrOf(t, func() {
				if got := deleteRows(t, wk, access.AsUser(user)); !slices.Equal(got, want) {
					t.Errorf("%s is shown %v, want %v", user, got, want)
				}
			})
			deletion = plaintest.StderrOf(t, func() {
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := wk.DeleteSpaceOp(ph, access.AsUser(user), "~alice", "", "", deleteSearch); !errors.Is(err, refusal.ErrNotFound) {
						t.Errorf("the home's deletion by %s: %v", user, err)
					}
				})
			})
			return rows, deletion
		}
		if rows, deletion := asked("dana", nil); strings.Contains(rows+deletion, why) {
			t.Errorf("while alice is there: %s%s", rows, deletion)
		}
		delete(wk.Settings().Users, "alice")
		rows, deletion := asked("dana", []PrivateClosed{{"alice", "journal"}})
		for what, log := range map[string]string{"the rows": rows, "the deletion": deletion} {
			if !strings.Contains(log, why) || !strings.Contains(log, store.ReposListName) {
				t.Errorf("%s logged %q", what, log)
			}
		}
		if rows, deletion := asked("bob", nil); strings.Contains(rows+deletion, why) {
			t.Errorf("bob: %s%s", rows, deletion)
		}
	})
}

// Close names Delete for good as the step after it, and so does Only me of
// a closed space's name.
func TestClosesWordsNameDeleteForGood(t *testing.T) {
	for _, said := range []string{string(msgPrivateSpaceEndAsk), string(msgPrivateSpaceClosed)} {
		if !strings.Contains(said, "delete it for good") {
			t.Errorf("doesn't name it: %s", said)
		}
	}
}
