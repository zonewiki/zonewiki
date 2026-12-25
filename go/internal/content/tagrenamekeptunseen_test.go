package content

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskfiles"
)

// tagRenameKeptTask: the task file rel holds one task, of these tags and
// with these notes.
func tagRenameKeptTask(t *testing.T, cn *Content, rel, notes string, tags ...string) {
	t.Helper()
	accesstest.WriteOnDisk(t, cn.Access, rel, "") // its folder
	task := &access.Task{ID: "t-kept", Title: "Kept", Description: notes, Tags: tags, CreatedAt: "2026-01-02T10:00:00"}
	if err := taskfiles.Write(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []*access.Task{task}, false); err != nil {
		t.Fatal(err)
	}
}

// The tag where the asker doesn't see it, whatever the reason (a space they
// left, an ended or erased one, one whose file can't be read, another
// user's own), is told by neither word: with the tag elsewhere the rename
// says nothing is kept, and with it nowhere else there is no such tag,
// before any merge is offered. An archived space's, read by all in it and
// changed by none, its owner neither, is told as any other only read.
func TestTagRenameKeptTellsNothingOfWhatIsUnseen(t *testing.T) {
	bobs := func(t *testing.T, cn *Content) {
		accesstest.WriteOnDisk(t, cn.Access, "dev/b.md", "# B\n")
		tagRenameKeptTask(t, cn, "dev/_tasks/tasks.json", "", "else")
		accesstest.WriteOnDisk(t, cn.Access, "~/bob/home/p.md", "# P\n\n[[tasks: tag=old]]\n")
		tagRenameKeptTask(t, cn, "~/bob/home/_tasks/tasks.json", "", "old")
	}
	space := func(text string) func(*testing.T, *Content) {
		return func(t *testing.T, cn *Content) { accesstest.WriteSpace(t, cn.Access, "dev", text) }
	}
	for name, c := range map[string]struct {
		user string
		hide func(*testing.T, *Content)
		kept bool
	}{
		"left":           {"alice", space("members = bob:owns\n"), false},
		"ended":          {"alice", space("members = bob:owns, alice:reads\nended = yes\n"), false},
		"ended, its own": {"bob", space("members = bob:owns, alice:reads\nended = yes\n"), false},
		"erased":         {"bob", space("ended = erased\n"), false},
		"unreadable":     {"alice", space("members = bob:owns, alice:reads\nnokey = 1\n"), false},
		"another's own":  {"alice", bobs, false},
		"archived":       {"bob", space("members = bob:owns, alice:reads\narchived = yes\n"), true},
	} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameKeptWiki(t)
			c.hide(t, cn)
			user := access.AsUser(c.user)
			plan, err := cn.CheckTagRename(user, "old", "new", false)
			if err != nil {
				t.Fatal(err)
			}
			if plan.kept != c.kept || plan.tasks != 1 || len(plan.pages) != 1 {
				t.Errorf("beside a rename: kept %v, %d tasks, %d pages", plan.kept, plan.tasks, len(plan.pages))
			}
			tagRenameKeptUntag(t, cn)
			kind, want := refusal.RefusedNotFound, pages.MsgTagRenameNoTag.With().String()
			if c.kept {
				kind, want = refusal.RefusedReadOnly, pages.MsgTagRenameReadOnly.With().String()
			}
			ph := sharedtest.HoldPages(t, cn)
			for _, to := range []string{"new", "other"} { // other: a name in use
				tagRenameKeptRefused(t, cn, ph, user, to, kind, want)
			}
		})
	}
}

// A task the asker only reads that merely links to the tag's view keeps
// nothing where the tag is theirs alone (another tag than the one linked
// to), and keeps the old name where the tag is a shared one.
func TestTagRenameKeptByATasksLink(t *testing.T) {
	for name, own := range map[string]bool{"hers alone": true, "a shared one": false} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameKeptWiki(t)
			if own {
				tagRenameKeptUntag(t, cn)
				accesstest.WriteOnDisk(t, cn.Access, "~/alice/home/p.md", "# P\n\n[[tasks: tag=old]]\n")
			}
			accesstest.WriteOnDisk(t, cn.Access, "dev/b.md", "# B\n")
			dev := "dev/_tasks/tasks.json"
			tagRenameKeptTask(t, cn, dev, "[t](/tasks?tag=old)", "else")
			was := plaintest.FileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(dev)))
			done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
			if err != nil {
				t.Fatal(err)
			}
			if done.Kept == own {
				t.Errorf("the rename says %+v", done)
			}
			if plaintest.FileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(dev))) != was {
				t.Error("dev's task changed")
			}
		})
	}
}
