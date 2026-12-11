package wiki

// What Deleted Pages offers for a name (docs/spec/navigation.md, Deleted
// Pages): its line, its title's version, its Restore and the prompt at the
// name's address are the one page, the newest a commit took out of its
// place, brought back as it was last, whatever the name's history follows
// to since.

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
)

// listedBy: the commit Deleted Pages lists the name slug by ("" for none).
func listedBy(wk *Wiki, slug string) string {
	for _, p := range wk.ListDeletedPages() {
		if p.Slug == slug {
			return p.Sha
		}
	}
	return ""
}

// A task's files are no pages: a task's .md file the main space's folder
// kept before the upgrade (alice's private task's, moved to her space by
// it), one deleted there since and one deleted in dev's folder are in no
// Deleted Pages, offered by no prompt and read by no door of the list.
func TestATasksFilesAreNoDeletedPages(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/notes.md"
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "# Hushed\n\nAlice's own.\n"})
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"_tasks/files/t-shared/plain.md", "spaces/dev/_tasks/files/t-dev/spec.md"} {
		commitFiles(t, wk, "Upload "+f, map[string]string{f: "# File\n"})
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(f))
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := wk.GitCommit("alice", "Delete "+f, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"_tasks/files/t-alice/notes", "_tasks/files/t-shared/plain", "spaces/dev/_tasks/files/t-dev/spec"} {
		if sha := listedBy(wk, slug); sha != "" {
			t.Errorf("Deleted Pages lists %s", slug)
		}
		if sha, _, _, ok := wk.LastDeletion(access.AsUser("alice"), slug); ok {
			t.Errorf("the prompt at %s offers %s", slug, sha)
		}
	}
}
