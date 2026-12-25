package tasks

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// sameIDUploads: every file kept for a task of the id, its text by its rel.
func sameIDUploads(t *testing.T, cn *Tasks) map[string]string {
	t.Helper()
	held := map[string]string{}
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		if strings.Contains(e.Rel, "/"+sameIDWritten+"/") {
			held[e.Rel], _ = accesstest.Read(cn.Access, e.Rel)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return held
}

// A task moved to another space takes its files there, and only there, also
// where a third owner has a task of its id, whose own file, text and place
// stay as they are.
func TestAMovedTasksUploadGoesWhereItGoes(t *testing.T) { sameIDUploadMoves(t) }

func TestSQLiteAMovedTasksUploadGoesWhereItGoes(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAMovedTasksUploadGoesWhereItGoes")
	sameIDUploadMoves(t)
}

func sameIDUploadMoves(t *testing.T) {
	inbox, main, journal := taskmodel.UserOwner("alice"), taskmodel.SharedOwner(), taskmodel.PrivateSpaceOwner("alice", "journal")
	garden, yard, wide := taskmodel.SpaceOwner("garden"), taskmodel.SpaceOwner("yard"), taskmodel.SpaceOwner("wide")
	lists := map[access.Owner]string{main: "board", garden: "beds", yard: "plots", wide: "commons"}
	upload := func(o access.Owner) string {
		folder, _ := place.TaskFilesFolder(o, sameIDWritten)
		return layouttest.Uploads(folder, "scan.png")
	}
	for _, c := range []struct{ from, other, to access.Owner }{
		{inbox, garden, journal}, {main, inbox, yard}, {inbox, garden, yard}, {inbox, yard, wide}, {inbox, garden, wide}, {inbox, wide, yard},
		{inbox, garden, main}, {main, garden, wide}, {main, garden, yard}, {garden, yard, wide}, {garden, wide, yard},
	} {
		t.Run(c.from.String()+" to "+c.to.String()+" beside "+c.other.String(), func(t *testing.T) {
			cn := sameIDWiki(t, nil)
			ref := strings.TrimPrefix(c.to.String(), "@") + "/" + lists[c.to]
			if c.to == main {
				ref = lists[main]
			}
			if c.to == journal {
				cn.WithPagesLocked(func(ph shared.PagesHeld) {
					var err error
					if ref, err = cn.CreateListOp(ph, access.AsUser("alice"), "diary", true, false, "journal", ""); err != nil {
						t.Fatal(err)
					}
				})
			}
			want, path := map[string]string{}, ""
			for _, o := range []access.Owner{c.from, c.other} {
				path = cn.TaskFiles.PathIn(o, lists[o], "tasks.json")
				storeTasksByHand(t, cn, path,
					&access.Task{ID: sameIDWritten, Title: "of " + o.String(), List: lists[o], Owner: o, CreatedAt: "2026-01-01T00:00:00Z"},
					&access.Task{ID: strings.Replace(sameIDWritten, "e5", "aa", 1), Title: "Beside", List: lists[o], Owner: o, CreatedAt: "2026-01-02T00:00:00Z"})
				accesstest.ByHandAt(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(upload(o))), "scan of "+o.String())
				want[map[bool]string{true: upload(c.to), false: upload(o)}[o == c.from]] = "scan of " + o.String()
			}
			if _, _, first, err := findForWriteSameID(cn, access.AsUser("alice"), sameIDWritten); err != nil || first.Owner != c.from {
				t.Fatalf("a write takes %+v, %v", first, err)
			}
			before, _ := accesstest.Read(cn.Access, accesstest.Rel(cn.Access, path)) // the other's
			if err := sameIDUpdate(cn, "list", ref); err != nil {
				t.Fatal(err)
			}
			if got := sameIDUploads(t, cn); !maps.Equal(got, want) {
				t.Errorf("the files are %v, want %v", got, want)
			}
			if got := sameIDHeld(t, cn, c.to); got != "of "+c.from.String()+" open" {
				t.Errorf("%s's is %q", c.to, got)
			}
			if after, ok := accesstest.Read(cn.Access, accesstest.Rel(cn.Access, path)); !ok || after != before {
				t.Errorf("%s's file was\n%s\nis\n%s", c.other, before, after)
			}
		})
	}
}

// A position given to a task by its id is that task's, not the other
// owner's.
func TestAPositionIsTheTasksItself(t *testing.T) {
	main, garden := taskmodel.SharedOwner(), taskmodel.SpaceOwner("garden")
	cn := sameIDWiki(t, nil)
	sameIDOn(t, cn, main, "board", "tasks.json", "")
	sameIDOn(t, cn, garden, "beds", "tasks.json", "")
	if err := sameIDUpdate(cn, "position", "bottom"); err != nil {
		t.Fatal(err)
	}
	for o, want := range map[access.Owner]bool{main: true, garden: false} {
		open, _, err := cn.TaskFiles.OwnerTasksStrict(o)
		if err != nil || len(open) != 1 || (open[0].SortOrder != nil) != want {
			t.Errorf("%s's has a place: %v, want %v (%v)", o, !want, want, err)
		}
	}
}
