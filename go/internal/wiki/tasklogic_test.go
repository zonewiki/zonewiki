package wiki_test

import (
	"sort"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func titles(tasks []*access.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}

// What Zonewiki does over all task lists reaches every user's files: a rename's
// links, the archive of closed tasks, the search index.
func TestEveryUsersFiles(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"old": "# Old\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	mine := wikitest.NewTask(t, wk, "alice", "See [[old]]", true)
	changed, err := wk.RenamePageRefs(func(_ access.Owner, s string) string { return strings.ReplaceAll(s, "[[old]]", "[[new]]") })
	if err != nil || len(changed) != 1 || !strings.Contains(wikitest.FileText(t, wk.TaskFiles.PathIn("alice", "own", "tasks.json")), "[[new]]") {
		t.Errorf("rename: %v %v", changed, err)
	}
	last := wiki.JSONObj{}
	last.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, last, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: the start of Zonewiki files it into her archive, that month's.
	own := func(file string) string { return wk.TaskFiles.PathIn("alice", "own", file) }
	done := taskfiles.ReadLenient(own("closed.json"))
	done[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(own("closed.json"), done, false); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	if !strings.Contains(wikitest.FileText(t, own("closed-2001-05.json")), mine.ID) || pagefiles.Exists(own("closed.json")) {
		t.Error("not archived in alice's files")
	}
	if pagefiles.Exists(wk.TaskFiles.ArchivePath("", "2001-05")) || pagefiles.Exists(wk.TaskFiles.ArchivePath("bob", "2001-05")) {
		t.Error("archived in someone else's files")
	}
	found := false
	for _, d := range wk.TaskSearchDocs() {
		found = found || d.TaskID() == mine.ID && d.Task.Owner == "alice"
	}
	if !found {
		t.Error("the search index lacks alice's task")
	}
	if !wk.TaskFiles.IDsLocked()[mine.ID] {
		t.Error("taskIDsLocked")
	}
}
