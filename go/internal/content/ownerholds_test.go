package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A start files no task of an ended space, nor of one whose file can't be
// read (whether it is ended isn't known): a hand-written task file there,
// which a start writes again in Zonewiki's format in an open space, is
// left as it is until Restore.
func TestAStartFilesNothingOfAClosedSpace(t *testing.T) {
	t.Parallel()
	const rel = "spaces/garden/_tasks/lists/x/tasks.json"
	for _, c := range []struct {
		name, file string
		filed      bool
	}{
		{"open", "title = The garden\nmembers = alice:owns\n", true},
		{"ended", "title = The garden\nmembers = alice:owns\nended = yes\n", false},
		{"unreadable", "members = alice:owns\n[x\n", false},
	} {
		cn := listsContentOpsWiki(t)
		putFile(t, cn, "spaces/garden/_tasks/lists.json", []byte(`{"lists":[{"name":"x"}]}`))
		putFile(t, cn, rel, []byte(ownerHoldsOneTask))
		writeSpace(t, cn, "garden", c.file)
		cn.TakeSpacesNow()
		_ = os.Remove(cn.TasksCheckedPath())
		cn.SetUpTasks()
		got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, rel))
		if filed := string(got) != ownerHoldsOneTask; filed != c.filed {
			t.Errorf("%s: filed %v: %s", c.name, filed, got)
		}
	}
}

// A start of a wiki not named yet over a space's task folder (spaces/ of
// a wiki before users, no space's file): its tasks are filed or skipped,
// never lost.
func TestAStartBeforeNamingLosesNoSpaceTask(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	putFile(t, cn, "spaces/garden/_tasks/lists.json", []byte(`{"lists":[{"name":"x"}]}`))
	putFile(t, cn, "spaces/garden/_tasks/lists/x/tasks.json", []byte(ownerHoldsOneTask))
	_ = os.Remove(cn.TasksCheckedPath())
	cn.SetUpTasks()
	var held []string
	_ = filepath.WalkDir(filepath.Join(cn.Cfg.Data, "spaces/garden/_tasks"), func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); err == nil && !d.IsDir() && strings.Contains(string(b), `"Water"`) {
			held = append(held, p)
		}
		return nil
	})
	if len(held) != 1 {
		t.Errorf("the space's task is in %q", held)
	}
}
