package search_test

// The search's task docs: what it keeps of the tasks, and of whose
// files it makes them.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// The saved docs of a task archive are a cache, written without a sync
// (atomicfile.WriteOwnerOnly): one a crash left empty, cut short or
// with zeros where its text was (a file of its full length whose blocks
// never reached the disk) is not trusted at a start: the archive is read
// again and the file made whole, so that the next start reads it instead.
func TestACutArchiveCacheIsMadeAgain(t *testing.T) {
	searchOnDiskOnly(t, "task files written and looked at by their path on disk (taskfiles.Write, pagefiles.Exists)")
	wk := testSearch(t, nil)
	searchWithUsers(t, wk, "alice")
	searchMustList(t, wk, "alice", "shop", false)
	closeIt := jsonobj.Obj{}
	closeIt.Set("completed", true)
	var ids []string
	for _, title := range []string{"Old errand", "Last errand"} {
		tk := searchNewTask(t, wk, "alice", title, false, "list", "shop", "description", "Zephyrscale audit")
		if _, err := wk.UpdateTask(access.AsUser("alice"), tk.ID, closeIt, ""); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tk.ID)
	}
	closed := wk.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed.json")
	tasks := wk.TaskFiles.ReadLenient(closed)
	for i := range tasks {
		tasks[i].ClosedAt = "2001-05-01T10:00:00"
	}
	if err := taskfiles.Write(closed, tasks, false); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	archive := wk.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed-2001-05.json")
	want := map[string]string{}
	start := func() (same, parsed bool) {
		forgetTaskRecords(wk)
		wk.TaskFiles.ForgetParsed()
		got := map[string]string{}
		for _, d := range wk.TaskSearchDocs() {
			if slices.Contains(ids, d.TaskID()) {
				got[d.TaskID()] = fmt.Sprintf("%s|%x|%s|%s", d.Task().Title, d.Key, d.Task().List, d.Task().ClosedAt)
			}
		}
		if len(want) == 0 {
			maps.Copy(want, got)
		}
		return len(got) == len(ids) && maps.Equal(got, want), wk.TaskFiles.KeepsParsed(archive)
	}
	start()
	whole, err := os.ReadFile(wk.ArchiveDocsPath(archive))
	if err != nil || len(whole) < 64 {
		t.Fatalf("no saved docs of the archive: %v", err)
	}
	zeros := func(from, to int) []byte {
		b := slices.Clone(whole)
		clear(b[from:to])
		return b
	}
	n := len(whole)
	damaged := map[string][]byte{"empty": nil, "cut short": whole[:n/2]}
	for _, at := range []int{n / 3, n / 2, 2 * n / 3, n - 40, n - 16, n - 4} {
		damaged[fmt.Sprintf("zeros at %d of %d", at, n)] = zeros(at, at+4)
	}
	damaged["zeros from the middle on"] = zeros(n/2, n)
	for name, cut := range damaged {
		if err := os.WriteFile(wk.ArchiveDocsPath(archive), cut, 0o600); err != nil {
			t.Fatal(err)
		}
		if same, parsed := start(); !same || !parsed {
			t.Errorf("%s: a start found the archived tasks as they are %v, read the archive %v", name, same, parsed)
		}
		if same, parsed := start(); !same || parsed {
			t.Errorf("%s, the start after: as they are %v, read the archive %v", name, same, parsed)
		}
	}
}

// The search keeps a task's record, not the task: what is long (its
// description, comments, history) is read from its file for a hit. Docs
// are made file by file: a change makes one file's anew and leaves the
// others as they are, unread; an archive's are kept in Zonewiki's folder, so a
// start knows the wiki's closed tasks of years without reading them, and
// whose they are is the folder's to say, never the saved file's.
func TestTheSearchKeepsRecordsOfTasks(t *testing.T) {
	searchOnDiskOnly(t, "task files written and looked at by their path on disk (taskfiles.Write, pagefiles.Exists)")
	wk := testSearch(t, nil)
	searchWithUsers(t, wk, "alice", "bob")
	searchMustList(t, wk, "alice", "shop", false)
	searchMustList(t, wk, "alice", "diary", true)
	milk := searchNewTask(t, wk, "alice", "Milk", false, "list", "shop", "description", "Oat, the barista kind")
	old := searchNewTask(t, wk, "alice", "Old errand", false, "list", "shop", "description", "Zephyrscale audit")
	hers := searchNewTask(t, wk, "alice", "Dear diary", false, "list", "private/diary", "description", "Quillfeather notes")
	if _, err := wk.AddComment(access.AsUser("bob"), milk.ID, "Two litres please", "Comment on task"); err != nil {
		t.Fatal(err)
	}
	// Two closed years ago, a shared one and one of hers: archives.
	closeIt := jsonobj.Obj{}
	closeIt.Set("completed", true)
	for _, id := range []string{old.ID, hers.ID} {
		if _, err := wk.UpdateTask(access.AsUser("alice"), id, closeIt, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{wk.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed.json"), wk.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "diary", "closed.json")} {
		tasks := wk.TaskFiles.ReadLenient(f)
		tasks[0].ClosedAt = "2001-05-01T10:00:00"
		if err := taskfiles.Write(f, tasks, false); err != nil {
			t.Fatal(err)
		}
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	archive, herArchive := wk.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "closed-2001-05.json"), wk.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "diary", "closed-2001-05.json")
	if !pagefiles.Exists(archive) || !pagefiles.Exists(herArchive) {
		t.Fatal("no archives to test with")
	}
	byID := func() map[string]*search.SearchDoc {
		out := map[string]*search.SearchDoc{}
		for _, d := range wk.TaskSearchDocs() {
			out[d.TaskID()] = d
		}
		return out
	}
	docs := byID()
	d := docs[milk.ID]
	if d == nil || d.Task().Description != "" || d.Task().Comments != nil || d.Task().History != nil || d.Task().Title != "Milk" || d.Task().List != "shop" {
		t.Fatalf("the record: %+v", d.Task())
	}
	if text, ok := d.TaskText(); !ok || !strings.Contains(text, "barista") || !strings.Contains(text, "Two litres") {
		t.Errorf("its text, from its file: %q", text)
	}
	if full := d.WholeTask(); full.Description == "" || len(full.Comments) != 1 || len(full.History) == 0 {
		t.Errorf("the whole task: %+v", full)
	}
	if !slices.Contains(d.IndexTokens(wk.Search), "barista") {
		t.Errorf("its tokens: %v", d.IndexTokens(wk.Search))
	}
	if docs[hers.ID].Task().Owner != taskmodel.UserOwner("alice") || docs[old.ID].Task().Owner != taskmodel.SharedOwner() || docs[old.ID].TaskStatus() != "done" || docs[old.ID].TaskYear(wk.Search) != "2001" {
		t.Errorf("the archives' docs: %+v %+v", docs[hers.ID].Task(), docs[old.ID].Tk)
	}
	// A change of one task: its file's docs anew, the others the docs they were.
	title := jsonobj.Obj{}
	title.Set("title", "Oat milk")
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, title, ""); err != nil {
		t.Fatal(err)
	}
	after := byID()
	if after[milk.ID] == d || after[milk.ID].Task().Title != "Oat milk" || after[old.ID] != docs[old.ID] || after[hers.ID] != docs[hers.ID] {
		t.Error("a change of one task: its doc is the old one, or another's is a new one")
	}
	// A start: nothing parsed, nothing known. The archives' docs come from
	// Zonewiki's folder, with their keys; the archives aren't read.
	forgetTaskRecords(wk)
	wk.TaskFiles.ForgetParsed()
	again := byID()
	if wk.TaskFiles.KeepsParsed(archive) || wk.TaskFiles.KeepsParsed(herArchive) {
		t.Error("a start read the archives for the search's docs")
	}
	for _, id := range []string{old.ID, hers.ID} {
		a, b := again[id], after[id]
		if a == nil || a.Key != b.Key || a.Tk.Path() != b.Tk.Path() || a.Tk.Edited != b.Tk.Edited || a.Tk.Sum != b.Tk.Sum || a.Task().Title != b.Task().Title || a.Task().Owner != b.Task().Owner || a.Task().ClosedAt != b.Task().ClosedAt {
			t.Errorf("an archive's doc from Zonewiki's folder: %+v %+v, was %+v %+v", a.Task(), a.Tk, b.Task(), b.Tk)
		}
	}
	if text, ok := again[old.ID].TaskText(); !ok || !strings.Contains(text, "Zephyrscale") {
		t.Errorf("an archived task's text, read when asked for: %q", text)
	}
	// What is saved names no owner: hers is hers by its folder alone.
	// What is saved has her record; whose it is comes from the archive's folder.
	if raw, _ := os.ReadFile(wk.ArchiveDocsPath(herArchive)); !strings.Contains(string(raw), "Dear diary") || strings.Contains(string(raw), "Quillfeather") {
		t.Errorf("what is saved of her archive: %q", raw)
	}
	if d := again[hers.ID]; !wk.DocVisible(access.AsUser("alice"), d) || wk.DocVisible(access.AsUser("bob"), d) {
		t.Error("who sees her archived task")
	}
	// A start's first search: by the index file, which has every task's
	// words; an archive is read for a hit in it, not to search.
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("alice")}, "barista", 5, "", false); len(got) == 0 {
		t.Fatal("no hit before the start")
	}
	restartSearch(wk)
	forgetTaskRecords(wk)
	wk.TaskFiles.ForgetParsed()
	before := taskfiles.Parsed()
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("alice")}, "barista", 5, "", false); len(got) == 0 || got[0].TaskID() != milk.ID {
		t.Errorf("a start's search for an open task: %d hits", len(got))
	}
	// (Her own archive is read: what is private is in no index file, its
	// words are added for its user at each search's index.)
	if wk.TaskFiles.KeepsParsed(archive) {
		t.Errorf("a start's first search read the shared archive (%d files parsed)", taskfiles.Parsed()-before)
	}
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("alice")}, "zephyrscale", 5, "", false); len(got) == 0 || got[0].TaskID() != old.ID {
		t.Errorf("a search for an archived task: %d hits", len(got))
	}
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("bob")}, "quillfeather", 5, "", false); len(got) != 0 {
		t.Errorf("bob finds her archived task: %d hits", len(got))
	}
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("alice")}, "quillfeather", 5, "", false); len(got) == 0 || got[0].TaskID() != hers.ID {
		t.Errorf("she doesn't find her archived task: %d hits", len(got))
	}
	// Her own archive was read for her index once; a change elsewhere makes
	// her index anew without reading it again (viewTokens).
	wk.TaskFiles.ForgetParsed()
	other := jsonobj.Obj{}
	other.Set("title", "Oat milk, two litres")
	if _, err := wk.UpdateTask(access.AsUser("alice"), milk.ID, other, ""); err != nil {
		t.Fatal(err)
	}
	if got := wk.Retrieve(&shared.Req{User: access.AsUser("alice")}, "litres", 5, "", false); len(got) == 0 || got[0].TaskID() != milk.ID {
		t.Errorf("a search after a change: %d hits", len(got))
	}
	if wk.TaskFiles.KeepsParsed(herArchive) {
		t.Error("her index made anew read her archive again")
	}
	// The archive changes: what was saved is of another file, and is not taken.
	if _, err := wk.UpdateTask(access.AsUser("alice"), old.ID, title, ""); err != nil {
		t.Fatal(err)
	}
	if got := byID()[old.ID]; got.Task().Title != "Oat milk" {
		t.Errorf("after the archive changed: %+v", got.Task())
	}
}

// The search keeps nothing per viewer: each user's private tasks are one
// layer, made once and kept while they are the same tasks, however many
// others search in between, and everyone finds their own and nobody else's.
func TestTheSearchKeepsNothingPerViewer(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	var names []string
	for i := 0; i < 12; i++ {
		names = append(names, "user"+string(rune('a'+i)))
	}
	searchWithUsers(t, wk, names...)
	searchMustList(t, wk, names[0], "team", false)
	searchNewTask(t, wk, names[0], "Shared zephyrscale audit", false, "list", "team")
	for _, u := range names {
		searchNewTask(t, wk, u, "Own quillfeather of "+u, true)
	}
	restartSearch(wk)
	finds := func(u string) (own, others int) {
		for _, d := range wk.Retrieve(&shared.Req{User: access.AsUser(u)}, "quillfeather", 50, "", false) {
			if d.Task().Owner == taskmodel.UserOwner(u) {
				own++
			} else {
				others++
			}
		}
		return
	}
	// The places' indexes made, of whichever index the search asks (the
	// sections'), and how many docs each has changed since it was made.
	changes := map[search.DocPlace]int{}
	layers := func() map[search.DocPlace]*search.DocIndex {
		made := map[search.DocPlace]*search.DocIndex{}
		for _, c := range []*search.IndexCache{&wk.SearchIndexCache, &wk.ChunkIndexCache} {
			c.Mu.Lock()
			for p, l := range c.Places {
				if l.Base != nil {
					if made[p] != nil {
						t.Fatal("both indexes are asked: tell them apart here")
					}
					made[p], changes[p] = l.Base, len(l.Dead)+len(l.Delta)
				}
			}
			c.Mu.Unlock()
		}
		return made
	}
	var first map[search.DocPlace]*search.DocIndex
	for round := 0; round < 2; round++ {
		for _, u := range names {
			if own, others := finds(u); own != 1 || others != 0 {
				t.Fatalf("round %d, %s finds %d of their own and %d of others", round, u, own, others)
			}
			if got := wk.Retrieve(&shared.Req{User: access.AsUser(u)}, "zephyrscale", 5, "", false); len(got) != 1 {
				t.Fatalf("%s finds %d shared tasks", u, len(got))
			}
		}
		if round == 0 {
			first = layers()
			if len(first) != len(names)+1 {
				t.Fatalf("%d layers made, want one for each of the %d users' tasks and the shared place's", len(first), len(names))
			}
		}
	}
	// The second round made none anew: every viewer's is still the one.
	if again := layers(); !maps.Equal(first, again) {
		t.Error("a layer was made again though its tasks are the same")
	}
	// One user's new private task is a change to their index, and only to
	// theirs; none is made anew for it.
	searchNewTask(t, wk, names[3], "Own quillfeather again", true)
	for _, u := range names {
		want := 1
		if u == names[3] {
			want = 2
		}
		if own, others := finds(u); own != want || others != 0 {
			t.Fatalf("after a new task, %s finds %d of their own and %d of others", u, own, others)
		}
	}
	if again := layers(); !maps.Equal(first, again) {
		t.Error("an index was made again for one new task")
	}
	for p, n := range changes {
		if (n > 0) != (p.Name == names[3]) {
			t.Errorf("the index of %s has %d changes after a new task of %s", p.Name, n, names[3])
		}
	}
}

// forgetTaskRecords: as at a start, no task's record known, nor its search
// doc (TaskRecords, TaskSearchDocs).
func forgetTaskRecords(wk *searchWiki) {
	wk.TaskDocs.Mu.Lock()
	defer wk.TaskDocs.Mu.Unlock()
	wk.TaskDocs.Done, wk.TaskDocs.Docs = false, nil
	wk.TaskRecs.Mu.Lock()
	defer wk.TaskRecs.Mu.Unlock()
	wk.TaskRecs.Done, wk.TaskRecs.Files = false, nil
}

// What Zonewiki does over all task lists reaches every user's files: a rename's
// links, the archive of closed tasks, the search index.
func TestEveryUsersFiles(t *testing.T) {
	searchOnDiskOnly(t, "task files written and looked at by their path on disk (taskfiles.Write, pagefiles.Exists)")
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/old": "# Old\n"})
	searchWithUsers(t, wk, "alice", "bob")
	mine := searchNewTask(t, wk, "alice", "See [[/main/old]]", true)
	from, to := filepath.Join(wk.Cfg.Data, "main/old.md"), filepath.Join(wk.Cfg.Data, "main/new.md")
	var linkErr, err error
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		_, linkErr, err = wk.MoveWithLinks(ph, access.AsUser(""), [][2]string{{from, to}}, map[string]string{"main/old": "main/new"}, map[string]string{"main/new": to}, "Move", "main/new", "", nil, nil)
	})
	if err != nil || linkErr != nil || !strings.Contains(searchFileText(t, wk.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "own", "tasks.json")), "[[/main/new]]") {
		t.Errorf("rename: %v %v", linkErr, err)
	}
	last := jsonobj.Obj{}
	last.Set("completed", true)
	if _, err := wk.UpdateTask(access.AsUser("alice"), mine.ID, last, ""); err != nil {
		t.Fatal(err)
	}
	// Closed years ago: the start of Zonewiki files it into her archive, that month's.
	own := func(file string) string { return wk.TaskFiles.PathIn(taskmodel.UserOwner("alice"), "own", file) }
	done := wk.TaskFiles.ReadLenient(own("closed.json"))
	done[0].ClosedAt = "2001-05-01T10:00:00"
	if err := taskfiles.Write(own("closed.json"), done, false); err != nil {
		t.Fatal(err)
	}
	wk.TaskFiles.ArchiveOldClosed(wk.TaskFiles.EveryOwner(), "Write the task files in Zonewiki's format", "Archive closed tasks")
	if !strings.Contains(searchFileText(t, own("closed-2001-05.json")), mine.ID) || pagefiles.Exists(own("closed.json")) {
		t.Error("not archived in alice's files")
	}
	if pagefiles.Exists(wk.TaskFiles.ArchivePath(taskmodel.SharedOwner(), "2001-05")) || pagefiles.Exists(wk.TaskFiles.ArchivePath(taskmodel.UserOwner("bob"), "2001-05")) {
		t.Error("archived in someone else's files")
	}
	found := false
	for _, d := range wk.TaskSearchDocs() {
		found = found || d.TaskID() == mine.ID && d.Task().Owner == taskmodel.UserOwner("alice")
	}
	if !found {
		t.Error("the search index lacks alice's task")
	}
	if ids, err := wk.TaskFiles.IDsLocked(); err != nil || !ids[mine.ID] {
		t.Error("taskIDsLocked")
	}
}

// A task's text names the list its file has the task in, not the one the
// index's record had (a task moved since the index was made): only where
// that list may be named.
func TestATasksTextNamesTheListOfItsFile(t *testing.T) {
	wk := testSearch(t, nil)
	searchWithUsers(t, wk, "alice")
	searchMustList(t, wk, "alice", "shop", false)
	searchMustList(t, wk, "alice", "layoffs", false)
	task := searchNewTask(t, wk, "alice", "Write letter", false, "list", "shop")
	docs := wk.TaskSearchDocs()
	at := slices.IndexFunc(docs, func(d *search.SearchDoc) bool { return d.TaskID() == task.ID })
	if at < 0 {
		t.Fatal("no doc of the task")
	}
	d := docs[at]
	moved := d.WholeTask()
	moved.List = "layoffs"
	text, err := taskmodel.Encode([]*access.Task{moved})
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := wk.WikiRel(d.Tk.Path())
	searchByHand(t, wk, rel, &text)
	names := wk.TaskLists(access.AsUser("alice"))
	if text := d.TaskTextNaming(names); !strings.Contains(text, "layoffs") {
		t.Errorf("with every list named: %q", text)
	}
	delete(names, "layoffs")
	if text := d.TaskTextNaming(names); !strings.Contains(text, "Write letter") || strings.Contains(text, "layoffs") {
		t.Errorf("with the file's list not to be named: %q", text)
	}
}
