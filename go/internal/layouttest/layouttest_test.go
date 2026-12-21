package layouttest

import "testing"

func TestPathsAreTheLayoutsOwn(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{Main, "main"},
		{Own("alice"), "~/alice/home"},
		{Own("alice", "diary"), "~/alice/home/diary"},
		{Private("alice", "journal"), "~/alice/journal"},
		{Private("alice", "journal", "x"), "~/alice/journal/x"},
		{Space("dev", "plans"), "dev/plans"},
		{Addressed("~alice"), "~/alice/home"},
		{Addressed("~alice/journal"), "~/alice/journal"},
		{Addressed("dev"), "dev"},
		{Uploads(Main), "main/_assets"},
		{Uploads(Space("dev"), "a.png"), "dev/_assets/a.png"},
		{Tasks(Main), "main/_tasks"},
		{Tasks(Own("alice"), "x"), "~/alice/home/_tasks/x"},
		{ListsFile(Main), "main/_tasks/lists.json"},
		{ListsDir(Own("alice")), "~/alice/home/_tasks/lists"},
		{ListDir(Space("dev"), "shop"), "dev/_tasks/lists/shop"},
		{TasksFile(Main), "main/_tasks/tasks.json"},
		{TasksFile(Space("dev"), "shop"), "dev/_tasks/lists/shop/tasks.json"},
		{ClosedFile(Main, Latest), "main/_tasks/closed.json"},
		{ClosedFile(Main, "2026-03", "shop"), "main/_tasks/lists/shop/closed-2026-03.json"},
		{TaskFiles(Own("alice"), "t1"), "~/alice/home/_tasks/files/t1"},
		{TaskUpload(Main, "t1"), "main/_tasks/files/t1/_assets"},
		{TaskUpload(Main, "t1", "f.txt"), "main/_tasks/files/t1/_assets/f.txt"},
		{MemberList("dev"), ".zone/spaces/dev"},
		{MemberList("~alice/shed"), ".zone/spaces/~alice/shed"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// A test's mistake panics rather than give a path no store keeps: two
// lists, a private space's name that is no store (home, ""), an address
// of no space's store (main).
func TestMistakenPathsAreRefused(t *testing.T) {
	for name, f := range map[string]func(){
		"TasksFile":    func() { TasksFile(Main, "shop", "work") },
		"ClosedFile":   func() { ClosedFile(Main, Latest, "shop", "work") },
		"Private home": func() { Private("alice", "home") },
		"Private none": func() { Private("alice", "") },
		"Addressed":    func() { Addressed("main") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s took a mistaken path", name)
				}
			}()
			f()
		}()
	}
}
