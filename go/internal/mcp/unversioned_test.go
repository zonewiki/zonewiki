package mcp

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// unversionedWiki: a wiki whose main space has the page main/drafts/kept
// in git and then a .gitignore of the lines ignore, and the page
// main/drafts/a on disk alone.
func unversionedWiki(t *testing.T, ignore string) *wiki.Wiki {
	t.Helper()
	wikitest.OnDiskOnly(t, "files on disk that .gitignore hides")
	wk := wikitest.ImportOpWiki(t)
	if text, failed := spacedToolsCall(t, wk, "write_page", map[string]any{"slug": "main/drafts/kept", "content": "# Kept\n\nwords\n"}, access.AsUser("alice")); failed {
		t.Fatal(text)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte(ignore), 0o666); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePageNow(t, wk, "main/drafts/a", "# A\n\nwords\n")
	return wk
}

// unversionedCall: a tool's answer to alice, its links aside; a refusal
// fails the test.
func unversionedCall(t *testing.T, wk *wiki.Wiki, tool string, args map[string]any) string {
	t.Helper()
	text, failed := spacedToolsCall(t, wk, tool, args, access.AsUser("alice"))
	if failed {
		t.Fatalf("%s %v: %s", tool, args, text)
	}
	return text
}

// unversionedHash: the hash read_page's answer gives.
func unversionedHash(t *testing.T, read string) string {
	t.Helper()
	_, hash, ok := strings.Cut(read, "hash: ")
	if !ok {
		t.Fatalf("no hash in %s", read)
	}
	return strings.Fields(hash)[0]
}

const unversionedPromise = "It can be restored from Deleted Pages"

// delete_page promises a way back only where there is one: not for a page
// git ignores or one in a git repository of its own, but for one git tracks
// in an ignored folder.
func TestDeletingAPageGitIgnoresPromisesNoRestore(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "drafts/\n")
	if got := unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/drafts/a"}); strings.Contains(got, unversionedPromise) || !strings.Contains(got, "can't be restored: git ignores the page") {
		t.Errorf("an ignored page: %s", got)
	}
	if got := unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/drafts/kept"}); !strings.Contains(got, unversionedPromise) || strings.Contains(got, "ignores") {
		t.Errorf("a tracked page in an ignored folder: %s", got)
	}
	if out, err := exec.Command("git", "init", "-q", filepath.Join(wk.Store.Cfg.Data, "main", "own")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	wikitest.WritePageNow(t, wk, "main/own/x", "# X\n")
	if got := unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/own/x"}); strings.Contains(got, unversionedPromise) || !strings.Contains(got, "or it lies in a git repository of its own") {
		t.Errorf("a page in a repository of its own: %s", got)
	}
}

// Where git can't say, no answer claims a version, a commit or a restore.
func TestGitFailingClaimsNoVersions(t *testing.T) {
	wk := unversionedWiki(t, "drafts/\n")
	wikitest.FailingGit(t, "status")
	var u unversioned
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { u = toolsFor(wk).unversionedPages(ph, "main/drafts/a") })
	if got := u.commits(", in one commit") + u.note(); strings.Contains(got, "in one commit") || !strings.Contains(got, "isn't known whether a version") {
		t.Errorf("a write: %s", got)
	}
}

// A write's commit says whether the page is in a version: git status isn't
// asked for the answer (the one run is KeepPending's, for a text not yet in
// git), but of a page the commit didn't take, which git ignores.
func TestAPageWriteAsksGitNoSecondStatus(t *testing.T) {
	wk := unversionedWiki(t, "drafts/a.md\n")
	asked := plaintest.CountingGit(t, "status")
	for _, c := range []struct {
		tool string
		args map[string]any
		want int
	}{
		{"write_page", map[string]any{"slug": "main/drafts/new", "content": "# New\n\nwords\n"}, 0},
		{"edit_page", map[string]any{"slug": "main/drafts/new", "old_string": "words", "new_string": "more"}, 1},
		{"append_to_page", map[string]any{"slug": "main/drafts/new", "content": "last"}, 1},
		{"replace_in_pages", map[string]any{"find": "last", "replace": "end", "dry_run": false}, 1},
		{"rename_page", map[string]any{"slug": "main/drafts/new", "new_slug": "main/drafts/b"}, 1},
		{"upload_file", map[string]any{"filename": "x.bin", "text": "bytes"}, 0},
		{"delete_page", map[string]any{"slug": "main/drafts/b"}, 1},
		{"edit_page", map[string]any{"slug": "main/drafts/a", "old_string": "words", "new_string": "more"}, 2},
	} {
		got := unversionedCall(t, wk, c.tool, c.args)
		if n := asked(); n != c.want || strings.Contains(got, "ignores") != (c.want == 2) {
			t.Errorf("%s %v: %d git status, want %d; %s", c.tool, c.args, n, c.want, got)
		}
	}
}

// Every tool that writes a page or an upload says that git ignores it, and
// none names a commit there; of a tracked page none says anything.
func TestAWriteOfAPageGitIgnoresSaysSo(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "drafts/\n*.bin\n")
	const says = "Zonewiki keeps no version of what is written there"
	over := map[string]any{"slug": "main/drafts/a", "content": "# A\n\nother words\n", "overwrite": true}
	read := unversionedCall(t, wk, "read_page", map[string]any{"slug": "main/drafts/a"})
	if got, failed := spacedToolsCall(t, wk, "write_page", over, access.AsUser("alice")); !failed || !strings.Contains(got, "Nothing was changed: git keeps nothing of “main/drafts/a.md”") || !strings.Contains(got, "base_hash") {
		t.Errorf("an overwrite of a text not read: %s", got)
	}
	if again := unversionedCall(t, wk, "read_page", map[string]any{"slug": "main/drafts/a"}); again != read {
		t.Errorf("refused, the page is\n%s\nwas\n%s", again, read)
	}
	over["base_hash"] = unversionedHash(t, read)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"write_page", map[string]any{"slug": "main/drafts/new", "content": "# New\n"}},
		{"write_page", over},
		{"edit_page", map[string]any{"slug": "main/drafts/a", "old_string": "other", "new_string": "more"}},
		{"append_to_page", map[string]any{"slug": "main/drafts/a", "content": "last"}},
		{"replace_in_pages", map[string]any{"find": "more words", "replace": "few words", "dry_run": false}},
		{"rename_page", map[string]any{"slug": "main/drafts/a", "new_slug": "main/drafts/b"}},
		{"rename_page", map[string]any{"slug": "main/drafts/", "new_slug": "main/old/drafts/"}},
		{"upload_file", map[string]any{"filename": "x.bin", "text": "bytes"}},
	} {
		got := unversionedCall(t, wk, c.tool, c.args)
		if !strings.Contains(got, says) || strings.Contains(got, "in one commit") {
			t.Errorf("%s %v: %s", c.tool, c.args, got)
		}
	}
	for _, ignore := range []string{"*.md\n", "drafts/\n"} { // the page, or its folder
		wk = unversionedWiki(t, ignore)
		got := unversionedCall(t, wk, "edit_page", map[string]any{"slug": "main/drafts/kept", "old_string": "words", "new_string": "more"})
		got += unversionedCall(t, wk, "replace_in_pages", map[string]any{"find": "more", "replace": "less", "dry_run": false})
		if strings.Contains(got, "ignores") || !strings.Contains(got, "in one commit") {
			t.Errorf("a tracked page .gitignore names (%q): %s", ignore, got)
		}
		if got := unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/drafts/kept"}); !strings.Contains(got, unversionedPromise) {
			t.Errorf("its delete (%q): %s", ignore, got)
		}
	}
}

// A tracked page moved into an ignored folder is a new file there, which
// git ignores: said; one moved out of it is one like any other.
func TestAMoveSaysWhetherGitIgnoresItsNewPlace(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "drafts/\n")
	if got := unversionedCall(t, wk, "rename_page", map[string]any{"slug": "main/drafts/kept", "new_slug": "main/kept"}); strings.Contains(got, "ignores") {
		t.Errorf("moved out: %s", got)
	}
	if got := unversionedCall(t, wk, "rename_page", map[string]any{"slug": "main/kept", "new_slug": "main/drafts/kept"}); !strings.Contains(got, "git ignores main/drafts/kept.md") {
		t.Errorf("moved in: %s", got)
	}
}

// A page brought back into a folder git ignores since is in no version.
func TestRestoringWhereGitIgnoresSaysSo(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "")
	unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/drafts/kept"})
	log, err := wk.Pages.GitLog(wk.Access.PagePathKey("main/drafts/kept"), 2)
	if err != nil || len(log) != 2 {
		t.Fatal(log, err)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte("drafts/\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got := unversionedCall(t, wk, "restore_page", map[string]any{"slug": "main/drafts/kept", "version": string(log[1].Sha.ID)}); !strings.Contains(got, "git ignores main/drafts/kept.md") {
		t.Error(got)
	}
}

// So is one an undo brings back, which is then no change to undo.
func TestAnUndoWhereGitIgnoresPromisesNoUndo(t *testing.T) {
	t.Parallel()
	for ignore, ignored := range map[string]bool{"drafts/\n": true, "": false} {
		wk := unversionedWiki(t, "")
		unversionedCall(t, wk, "delete_page", map[string]any{"slug": "main/drafts/kept"})
		log, err := wk.Pages.GitLog(wk.Access.PagePathKey("main/drafts/kept"), 1)
		if err != nil || len(log) != 1 {
			t.Fatal(log, err)
		}
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte(ignore), 0o666); err != nil {
			t.Fatal(err)
		}
		got := unversionedCall(t, wk, "undo_changes", map[string]any{"versions": []string{string(log[0].Sha.ID) + "@main"}})
		if strings.Contains(got, "can be undone") == ignored || strings.Contains(got, "git ignores main/drafts/kept.md") != ignored {
			t.Errorf(".gitignore %q: %s", ignore, got)
		}
	}
}

// So is an upload an undo brings back, what it writes in a task file, and a
// task file it takes away that a person took out of git.
func TestAnUndoOfAnUploadOrATaskGitIgnoresSaysSo(t *testing.T) {
	t.Parallel()
	upload, open := layouttest.Uploads(layouttest.Main, "x.bin"), layouttest.Tasks(layouttest.Main, "lists", "chores", "tasks.json")
	closed := layouttest.ClosedFile(layouttest.Main, layouttest.Latest, "chores")
	closeTask := func(t *testing.T, wk *wiki.Wiki) { // the list's one task closed, so its file of open ones is gone
		unversionedCall(t, wk, "create_task_list", map[string]any{"name": "chores", "space": "main"})
		unversionedCall(t, wk, "create_task", map[string]any{"title": "Sweep", "list": "main/chores"})
		unversionedCall(t, wk, "update_task", map[string]any{"id": wk.Access.TaskFiles.Open(access.AsUser("alice"))[0].ID, "status": "done"})
	}
	for file, c := range map[string]struct {
		change func(t *testing.T, wk *wiki.Wiki)
		back   bool // the undo brings the file back, else it takes it away
	}{
		upload: {func(t *testing.T, wk *wiki.Wiki) {
			wikitest.LandTexts(t, wk, "alice", "Add", map[string]*string{upload: plaintest.TextPtr("bytes")})
			wikitest.LandTexts(t, wk, "alice", "Delete", map[string]*string{upload: nil})
		}, true},
		open:   {closeTask, true},
		closed: {closeTask, false},
	} {
		for ignore, ignored := range map[string]bool{"*.bin\ntasks.json\nclosed.json\n": true, "": false} {
			wk := unversionedWiki(t, "")
			c.change(t, wk)
			there := func() bool {
				_, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, file))
				return err == nil
			}
			if there() == c.back {
				t.Fatalf("%s there before the undo: %v", file, !c.back)
			}
			sha := storetest.HeadSHA(t, wk.Store, "main")
			if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte(ignore), 0o666); err != nil {
				t.Fatal(err)
			}
			if ignored && !c.back {
				for _, args := range [][]string{{"rm", "-q", "--cached", strings.TrimPrefix(file, "main/")}, {"commit", "-q", "-m", "Untrack"}} {
					if r := storetest.GitIn(t, wk.Store, "main", args...); r.Code != 0 {
						t.Fatal(r.Stderr)
					}
				}
			}
			got := unversionedCall(t, wk, "undo_changes", map[string]any{"versions": []string{sha + "@main"}})
			if there() != c.back {
				t.Fatalf("%s there after the undo: %v", file, !c.back)
			}
			said := "Note: git ignores "
			if !c.back {
				said = "Note: git doesn't track "
			}
			_, note, _ := strings.Cut(got, said)
			note, _, _ = strings.Cut(note, "\n")
			if strings.Contains(got, "can be undone") == ignored || strings.Contains(note, file) != ignored {
				t.Errorf("%s, .gitignore %q: %s", file, ignore, got)
			}
		}
	}
	// The file of open ones there for another task: git holding nothing of it,
	// ignored or not, refuses no undo, as its text is made from it.
	untrack := [][]string{{"rm", "-q", "--cached", strings.TrimPrefix(open, "main/")}, {"commit", "-q", "-m", "Untrack"}}
	for name, c := range map[string]struct {
		ignore string
		git    [][]string
		said   string
		holds  []string
	}{
		"ignored":   {"tasks.json\n", untrack, "Note: git ignores " + open, []string{"Dust", "Sweep"}},
		"untracked": {"", untrack, "can be undone", []string{"Dust", "Sweep"}},
		"marked":    {"", [][]string{{"update-index", "--assume-unchanged", strings.TrimPrefix(open, "main/")}}, "git was told not to look at “" + open, []string{"Dust"}},
	} {
		if got, holds := unversionedUndoOverTasks(t, c.ignore, c.git); !strings.Contains(got, c.said) || !slices.Equal(holds, c.holds) {
			t.Errorf("%s, another task open: %s\nopen: %q, want %q and %q", name, got, holds, c.said, c.holds)
		}
	}
}

// unversionedUndoOverTasks: the answer to the undo of Sweep's close, Dust open
// in the same list, after the main space got the .gitignore ignore and git
// ran in it; and the titles then open, sorted.
func unversionedUndoOverTasks(t *testing.T, ignore string, git [][]string) (answer string, open []string) {
	t.Helper()
	wk := unversionedWiki(t, "")
	alice := access.AsUser("alice")
	unversionedCall(t, wk, "create_task_list", map[string]any{"name": "chores", "space": "main"})
	unversionedCall(t, wk, "create_task", map[string]any{"title": "Sweep", "list": "main/chores"})
	sweep := wk.Access.TaskFiles.Open(alice)[0].ID
	unversionedCall(t, wk, "create_task", map[string]any{"title": "Dust", "list": "main/chores"})
	unversionedCall(t, wk, "update_task", map[string]any{"id": sweep, "status": "done"})
	sha := storetest.HeadSHA(t, wk.Store, "main")
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte(ignore), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range git {
		if r := storetest.GitIn(t, wk.Store, "main", args...); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	answer, _ = spacedToolsCall(t, wk, "undo_changes", map[string]any{"versions": []string{sha + "@main"}}, alice)
	for _, task := range wk.Access.TaskFiles.Open(alice) {
		open = append(open, task.Title)
	}
	slices.Sort(open)
	return answer, open
}

// The task tools say it of the files tasks and lists are kept in.
func TestATaskWriteGitIgnoresSaysSo(t *testing.T) {
	t.Parallel()
	for _, ignored := range []bool{true, false} {
		ignore := ""
		if ignored {
			ignore = "_tasks/\n"
		}
		wk := unversionedWiki(t, ignore)
		say := func(tool string, args map[string]any) string {
			t.Helper()
			got := unversionedCall(t, wk, tool, args)
			if strings.Contains(got, "(.gitignore), so Zonewiki keeps no version") != ignored || ignored && strings.Contains(got, "in one commit") {
				t.Errorf("ignored %v: %s %v: %s", ignored, tool, args, got)
			}
			return got
		}
		say("create_task_list", map[string]any{"name": "chores", "space": "main"})
		say("create_task", map[string]any{"title": "Sweep", "list": "main/chores", "tags": []string{"home"}})
		id := ""
		for _, task := range wk.Access.TaskFiles.Open(access.AsUser("alice")) {
			id = task.ID
		}
		say("update_task", map[string]any{"id": id, "title": "Sweep it"})
		say("update_task", map[string]any{"ids": []string{id}, "add_tags": []string{"soon"}})
		say("update_task", map[string]any{"ids": []string{id}, "position": "top"})
		say("rename_task_tag", map[string]any{"tag": "home", "new_tag": "house"})
		say("rename_task_list", map[string]any{"list": "main/chores", "new_name": "jobs"})
		say("update_task", map[string]any{"id": id, "status": "done"})
	}
}

// A tag's rename names the ignored files it changed, a page and a task file
// alike, none it only read; where it changed none, it says its commit.
func TestATagRenameNamesTheIgnoredFilesItChangedAlone(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "drafts/\n_tasks/lists/\n")
	for _, list := range []string{"chores", "errands"} {
		unversionedCall(t, wk, "create_task_list", map[string]any{"name": list, "space": "main"})
		unversionedCall(t, wk, "create_task", map[string]any{"title": "Go", "list": "main/" + list, "tags": []string{list}})
	}
	unversionedCall(t, wk, "create_task", map[string]any{"title": "Rest", "tags": []string{"own"}})
	unversionedCall(t, wk, "append_to_page", map[string]any{"slug": "main/drafts/a", "content": "[[tasks: tag=chores]]"})
	got := unversionedCall(t, wk, "rename_task_tag", map[string]any{"tag": "chores", "new_tag": "jobs"})
	tasks := func(list string) string { return layouttest.Tasks(layouttest.Main, "lists", list, "tasks.json") }
	for file, named := range map[string]bool{tasks("chores"): true, "main/drafts/a.md": true, tasks("errands"): false} {
		if strings.Contains(got, file) != named {
			t.Errorf("%s named %v, want %v: %s", file, !named, named, got)
		}
	}
	if got := unversionedCall(t, wk, "rename_task_tag", map[string]any{"tag": "own", "new_tag": "mine"}); strings.Contains(got, "ignores") || !strings.Contains(got, "in one commit") {
		t.Errorf("no ignored file changed: %s", got)
	}
}

// In a group's and a private space, each a repository of its own, as in
// the main one; a page of theirs that is not ignored says nothing.
func TestAWriteGitIgnoresInEachSpaceSaysSo(t *testing.T) {
	t.Parallel()
	wk := unversionedWiki(t, "")
	for _, space := range []string{"dev", "~/alice/home"} {
		unversionedCall(t, wk, "write_page", map[string]any{"slug": space + "/shown", "content": "# Shown\n"})
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, space, ".gitignore"), []byte("drafts/\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		for name, ignored := range map[string]bool{"drafts/x": true, "drafts/y": true, "open": false} {
			got := unversionedCall(t, wk, "write_page", map[string]any{"slug": space + "/" + name, "content": "# X\n"})
			if strings.Contains(got, "git ignores "+space+"/"+name+".md") != ignored || strings.Contains(got, "isn't known") {
				t.Errorf("%s/%s: %s", space, name, got)
			}
		}
	}
}

// history of a page that is there and in no version says so and why, not
// that there is none of that name; one with versions from before git
// ignored it says that its text now is in none, one with a text not
// committed yet that it is newer.
func TestHistoryOfAPageInNoVersionSaysWhy(t *testing.T) {
	wk := unversionedWiki(t, "drafts/\n")
	wikitest.WritePageNow(t, wk, "main/loose", "# Loose\n")
	ask := func(slug, want string) {
		t.Helper()
		got, _ := spacedToolsCall(t, wk, "history", map[string]any{"slug": slug}, access.AsUser("alice"))
		if !strings.Contains(got, want) || strings.Contains(got, "list_pages") != (slug == "main/nosuch") {
			t.Errorf("history of %s: %s; want %q", slug, got, want)
		}
	}
	ask("main/nosuch", "No history for")
	ask("main/loose", "not committed yet")
	ask("main/drafts/a", "git ignores it (.gitignore)")
	unversionedCall(t, wk, "write_page", map[string]any{"slug": "main/open", "content": "# Open\n"})
	ask("main/open", "Versions of main/open, newest first (all 1)")
	wikitest.WritePageNow(t, wk, "main/open", "# Open\n\nmore\n")
	ask("main/open", "Versions of main/open (it has changes not committed yet, newer than the first version listed), newest first (all 1)")
	storetest.GitIn(t, wk.Store, "main", "rm", "-q", "--cached", "drafts/kept.md")
	storetest.GitIn(t, wk.Store, "main", "commit", "-q", "-m", "Untrack")
	ask("main/drafts/kept", "git ignores it (.gitignore)")
	wikitest.FailingGit(t, "status")
	ask("main/drafts/a", "couldn't say why")
	ask("main/drafts/kept", "isn't known")
}

// Who reads the wiki's guide without the main space, here a
// connection, sees none of its history: history says there is none, as of a
// page that isn't there, whatever git says of the page; who sees it is told why.
func TestHistoryOfTheGuideOutsideMainTellsNothingOfIt(t *testing.T) {
	wk := unversionedWiki(t, "wiki-guide.md\n")
	wikitest.WritePageNow(t, wk, "main/wiki-guide", "# Guide\n")
	alice := access.AsUser("alice")
	ask := func(who access.Asker, want string) {
		t.Helper()
		got, failed := spacedToolsCall(t, wk, "history", map[string]any{"slug": "main/wiki-guide"}, who)
		if !failed || !strings.Contains(got, want) {
			t.Errorf("history of the guide to %v: %s; want %q", who, got, want)
		}
	}
	const none = "No history for \"main/wiki-guide\". Use list_pages to find its slug."
	for _, state := range []struct{ ignore, why string }{{"wiki-guide.md\n", "git ignores it (.gitignore)"}, {"", "not committed yet"}} {
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte(state.ignore), 0o666); err != nil {
			t.Fatal(err)
		}
		ask(alice, state.why)
		ask(alice.WithSpaces([]string{"dev"}), none)
	}
	if text, failed := spacedToolsCall(t, wk, "read_page", map[string]any{"slug": "main/wiki-guide"}, alice.WithSpaces([]string{"dev"})); failed {
		t.Fatalf("the connection doesn't read the guide: %s", text)
	}
	storetest.GitIn(t, wk.Store, "main", "add", "wiki-guide.md")
	storetest.GitIn(t, wk.Store, "main", "commit", "-q", "-m", "Add the guide")
	ask(alice.WithSpaces([]string{"dev"}), none)
	wikitest.FailingGit(t, "status")
	ask(alice.WithSpaces([]string{"dev"}), none)
}

// An admin deletes the wiki's guide and is promised the way back, which
// they have outside the main space too: its versions, one of them restored.
func TestDeletingTheGuideOutsideMainPromisesItsRestore(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"alice", "bob"} {
		wk := unversionedWiki(t, "")
		main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
		if err := os.WriteFile(main, []byte("members = alice:owns\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev") // the file taken up
		for _, name := range []string{"alice", "bob"} {
			wk.Store.Settings().Users[name].Role = people.RoleAdmin
		}
		wikitest.LandTexts(t, wk, "alice", "Add the guide", map[string]*string{"main/wiki-guide.md": plaintest.TextPtr("# Guide\n")})
		args := map[string]any{"slug": "main/wiki-guide"}
		asked, _ := spacedToolsCall(t, wk, "delete_page", args, access.AsUser(who)) // the guide first, whose id the delete names
		_, id, _ := strings.Cut(asked, `guides set to ["`)
		id, _, _ = strings.Cut(id, `"`)
		args["guides"] = []string{id}
		got, failed := spacedToolsCall(t, wk, "delete_page", args, access.AsUser(who))
		if failed || !strings.Contains(got, unversionedPromise) {
			t.Errorf("%s deletes the guide: %s", who, got)
		}
		said, _ := spacedToolsCall(t, wk, "history", map[string]any{"slug": "main/wiki-guide"}, access.AsUser(who))
		rows := strings.Split(said, "\n")
		args["version"], _, _ = strings.Cut(rows[len(rows)-1], " ") // the oldest: the guide added
		if got, failed := spacedToolsCall(t, wk, "restore_page", args, access.AsUser(who)); failed || !strings.Contains(got, "Brought back") {
			t.Errorf("%s restores the guide: %s\nits history: %s", who, got, said)
		}
	}
}

// Every other delete promises the restore to who made it: of a page of
// one's own, of a space by a connection given that space alone, of the main
// space by who is in it.
func TestADeletePromisesARestoreToWhoSeesThePagesPast(t *testing.T) {
	t.Parallel()
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	wk := unversionedWiki(t, "")
	main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.WriteFile(main, []byte("members = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev") // the file taken up
	for _, name := range []string{"alice", "bob"} {
		wk.Store.Settings().Users[name].Role = people.RoleAdmin
	}
	for _, c := range []struct {
		slug string
		who  access.Asker
	}{
		{"main/notes/other", alice},
		{"~/bob/home/x", bob},
		{"dev/x", bob.WithSpaces([]string{"dev"})},
	} {
		wikitest.LandTexts(t, wk, "alice", "Add a page", map[string]*string{c.slug + ".md": plaintest.TextPtr("# Page\n\n" + c.slug + "\n")})
		args := map[string]any{"slug": c.slug}
		got, failed := spacedToolsCall(t, wk, "delete_page", args, c.who)
		if _, id, asked := strings.Cut(got, `guides set to ["`); asked { // the guide first, whose id the delete names
			id, _, _ = strings.Cut(id, `"`)
			args["guides"] = []string{id}
			got, failed = spacedToolsCall(t, wk, "delete_page", args, c.who)
		}
		if failed || !strings.Contains(got, unversionedPromise) || strings.Contains(got, "only by who is in the main space") {
			t.Errorf("%s deletes %s: %s", c.who.Name, c.slug, got)
		}
	}
}
