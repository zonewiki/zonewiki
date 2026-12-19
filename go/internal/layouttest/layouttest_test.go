package layouttest

import "testing"

func TestPathsAreTheLayoutsOwn(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{Own("alice"), "spaces/~/alice"},
		{Own("alice", "diary"), "spaces/~/alice/diary"},
		{Space("dev", "plans"), "spaces/dev/plans"},
		{Uploads(Main), "_assets"},
		{Uploads(Space("dev"), "a.png"), "spaces/dev/_assets/a.png"},
		{Tasks(Main), "_tasks"},
		{Tasks(Own("alice"), "x"), "spaces/~/alice/_tasks/x"},
		{ListsFile(Main), "_tasks/lists.json"},
		{ListDir(Space("dev"), "shop"), "spaces/dev/_tasks/lists/shop"},
		{TasksFile(Main), "_tasks/tasks.json"},
		{TasksFile(Space("dev"), "shop"), "spaces/dev/_tasks/lists/shop/tasks.json"},
		{ClosedFile(Main, ""), "_tasks/closed.json"},
		{ClosedFile(Main, "2026-03", "shop"), "_tasks/lists/shop/closed-2026-03.json"},
		{TaskFiles(Own("alice"), "t1"), "spaces/~/alice/_tasks/files/t1"},
		{TaskUpload(Main, "t1"), "_tasks/files/t1/_assets"},
		{TaskUpload(Main, "t1", "f.txt"), "_tasks/files/t1/_assets/f.txt"},
		{MemberList("dev"), ".zone/spaces/dev"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
