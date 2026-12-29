package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// homeFileDoors: what each question the doors ask of alice's home answers
// user, every yes by its name, and the titles they are given of it.
func homeFileDoors(ac *Access, user Asker) (open, titles []string) {
	const page, note = "~/alice/home/a", "~/alice/home/2026-12-29_1200"
	home, owner := place.Place{Kind: place.OfUser, Name: "alice"}, taskmodel.UserOwner("alice")
	list := tasksyntax.ListInfo{Owner: owner, Name: "attic"}
	for _, q := range []struct {
		what string
		yes  bool
	}{
		{"sees the page", ac.CanSee(user, page) && ac.CanFind(user, page) && ac.CanSeePath(user, page+".md")},
		{"sees the past", ac.CanSeeInHistory(user, page+".md")},
		{"writes the page", ac.CanWrite(user, page)},
		{"writes a note", ac.CanSee(user, note) && ac.CanWrite(user, note)},
		{"sees a task", ac.CanSeeTask(user, &Task{ID: "h1", Owner: owner}) && ac.CanSeeList(user, list)},
		{"writes a task", ac.CanWriteList(user, list) && ac.MayWriteTasksAt(user, home) == nil},
		{"has it", slices.Contains(ac.PrivatePlaces(user), home) && ac.SeesIn(user, "~/alice/home")},
		{"has all told", ac.PlacesTold(user) == nil},
	} {
		if q.yes {
			open = append(open, q.what)
		}
	}
	crumb, _ := ac.PlaceCrumb(home, user)
	for _, title := range []string{ac.SpaceTitleTo(home, user), ac.MarkLabelTo(home, user), crumb.Label} {
		if title != "" {
			titles = append(titles, title)
		}
	}
	if user.Name == "alice" {
		titles = append(titles, ac.PrivateSpaceTitle(user, place.HomeSpaceName))
	}
	return open, titles
}

// The file of a personal space, .zone/spaces/~alice/home, says its title and
// nothing else: whatever is there, alice reads and writes her pages, notes
// and tasks at home as without it, and an admin, another user, a visitor and
// a connection of hers not given Private get neither those nor the title.
// Not parallel: it reads the log.
func TestAHomesFileSaysItsTitleAlone(t *testing.T) {
	text := func(text string) func(*testing.T, string) {
		return func(t *testing.T, path string) { mustDo(t, os.WriteFile(path, []byte(text), 0o600)) }
	}
	for _, c := range []struct {
		what string
		put  func(t *testing.T, path string)
		want string
		log  string // of what the log says of the file, "" for nothing
	}{
		{"no file", func(*testing.T, string) {}, "Private", ""},
		{"empty", text(" \n"), "Private", ""},
		{"a title", text("title = Diary\n"), "Diary", ""},
		{"no title", text("title =\n"), "Private", ""},
		{"a direction character", text("title = Dia\u202ery\n"), "Private", ""},
		{"too long", text("title = " + strings.Repeat("x", 5000) + "\n"), "Private", ""},
		{"an unknown key", text("title = Diary\nDiary = yes\n"), "Private", "(.zone/spaces/~alice/home line 2)"},
		{"no setting", text("Diary\n"), "Private", "(.zone/spaces/~alice/home line 1)"},
		{"a section", text("[user bob]\ntitle = Diary\n"), "Private", "(.zone/spaces/~alice/home line 1)"},
		{"closed", text("title = Diary\nended = yes\n"), "Diary", ""},
		{"deleted", text("title = Diary\nended = erased\n"), "Diary", ""},
		{"an ended not known", text("title = Diary\nended = perhaps\n"), "Diary", ""},
		{"a made space's keys", text("title = Diary\nmembers = bob:owns, everyone\nlisted = yes\narchived = yes\n"), "Diary", ""},
		{"a folder", func(t *testing.T, path string) { mustDo(t, os.Mkdir(path, 0o700)) }, "Private", people.MsgSpaceNoFile},
		{"a link", func(t *testing.T, path string) {
			to := filepath.Join(t.TempDir(), "other")
			text("title = Diary\n")(t, to)
			mustDo(t, os.Symlink(to, path))
		}, "Private", people.MsgSpaceNoFile},
		{"not readable", func(t *testing.T, path string) {
			text("title = Diary\n")(t, path)
			modetest.Unreadable(t, path)
		}, "Private", "permission denied"},
		{"her folder not listed", func(t *testing.T, path string) {
			mustDo(t, os.RemoveAll(filepath.Dir(path)))
			text("title = Diary\n")(t, filepath.Dir(path))
		}, "Private", "those private spaces are no one's"},
	} {
		t.Run(c.what, func(t *testing.T) {
			ac := closedPrivateAccess(t, "")
			alice := AsUser("alice")
			want, _ := homeFileDoors(ac, alice)
			if len(want) != 8 {
				t.Fatalf("open to alice without a file: %q", want)
			}
			if c.what == "her folder not listed" { // whether she has a journal isn't told
				want = want[:7]
			}
			c.put(t, ac.StatePath(people.SpaceFilesDir, "~alice", "home"))
			log := plaintest.StderrOf(t, ac.TakeSpacesNow)
			if c.log == "" && strings.Contains(log, "can't be read") || !strings.Contains(log, c.log) || strings.Contains(log, "Diary") {
				t.Errorf("the log says %q, want %q in it", log, c.log)
			}
			open, titles := homeFileDoors(ac, alice)
			if !slices.Equal(open, want) || !slices.Equal(titles, []string{c.want, c.want, c.want, c.want}) {
				t.Errorf("alice: %q, want %q; titles %q, want %s", open, want, titles, c.want)
			}
			for _, user := range []Asker{AsUser("bob"), AsUser("dana"), AsUser(store.Visitor), {Name: "alice", NoPrivate: true}} {
				open, titles := homeFileDoors(ac, user)
				open = slices.DeleteFunc(open, func(what string) bool { return what == "has all told" })
				if titles = slices.DeleteFunc(titles, func(title string) bool { return title == "" }); len(open)+len(titles) > 0 {
					t.Errorf("%+v: %q, titles %q", user, open, titles)
				}
			}
		})
	}
}
