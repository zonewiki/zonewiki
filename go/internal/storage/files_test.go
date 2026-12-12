package storage

import "testing"

// A file's kind by its name alone (KindOf): in a _tasks folder a task
// file, in an _assets folder an upload (a task's too is a task file), a
// ".md" the Page rule takes a page, else other; a folder's name only as a
// whole part on the way, never the file's own name.
func TestKindOfTellsByTheName(t *testing.T) {
	t.Parallel()
	rules := NameRules{Page: func(slug string) bool { return slug != "refused" }}
	for rel, want := range map[string]Kind{
		"index.md": KindPage, "notes/a.md": KindPage, "refused.md": KindOther, "notes/a.txt": KindOther,
		"_assets/x.png": KindUpload, "spaces/dev/_assets/x.md": KindUpload, "_tasks/open.json": KindTask,
		"_tasks/files/t/_assets/f": KindTask, "spaces/dev/_tasks/x": KindTask, "_assets": KindOther, "x_assets/y": KindOther,
		"notes/_assetsx/y": KindOther, "notes/_assets": KindOther, ".md": KindOther,
	} {
		if got := KindOf(rules, rel); got != want {
			t.Errorf("%s: %d, want %d", rel, got, want)
		}
	}
}

// FileOK holds CleanRel whatever File says, and a nil File refuses all;
// FileFolderOK is the top or a folder a file directly in may be.
func TestFileOKHoldsCleanRel(t *testing.T) {
	t.Parallel()
	all := NameRules{File: func(string) bool { return true }}
	for _, rel := range []string{"", "../x", ".zone/x", "a//b", "/a"} {
		if all.FileOK(rel) {
			t.Errorf("%q taken", rel)
		}
	}
	if (NameRules{}).FileOK("a") || !all.FileOK("a/b.png") {
		t.Error("a nil File rule takes a name, or one that takes all refuses a clean one")
	}
	if !all.FileFolderOK("") || !all.FileFolderOK("a/_assets") || all.FileFolderOK(".git") || (NameRules{}).FileFolderOK("a") {
		t.Error("FileFolderOK")
	}
}
