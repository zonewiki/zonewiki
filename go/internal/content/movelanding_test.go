package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// moveLandingFile: the file rel of cn's wiki as it is ("" where it isn't
// there).
func moveLandingFile(cn *Content, rel string) string {
	if storetest.KeptWhole() {
		return accesstest.Text(cn.Access, rel)
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b)
}

// moveLandingPage: MovePage of the page slug to newSlug by alice, then
// done once the move may be made.
func moveLandingPage(ph shared.PagesHeld, cn *Content, slug, newSlug string, then func()) error {
	return moveLandingPageAs(ph, cn, "alice", slug, newSlug, then)
}

// moveLandingPageAs: moveLandingPage by user.
func moveLandingPageAs(ph shared.PagesHeld, cn *Content, user, slug, newSlug string, then func()) error {
	from := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	to := filepath.Join(cn.Cfg.Data, filepath.FromSlash(newSlug+".md"))
	_, err := cn.MovePage(ph, access.AsUser(user), from, to, slug, newSlug, "Move", func() error { then(); return nil }, nil, "")
	return err
}

// moveLandingShow: the subject and files (wiki rels, a line each) of the
// version back before the newest of the store key: git's show in key's
// repository; on a store that keeps the wiki whole (SQLite) its one
// history's, x5Show.
func moveLandingShow(t *testing.T, cn *Content, key string, back int) string {
	t.Helper()
	if storetest.KeptWhole() {
		return x5Show(t, cn, back)
	}
	lines := strings.Split(storetest.GitIn(t, cn.Store, key, "show", "--name-only", "--format=%s", fmt.Sprintf("HEAD~%d", back)).Stdout, "\n")
	for i, l := range lines[1:] {
		if l != "" {
			lines[i+1] = key + "/" + l
		}
	}
	return strings.Join(lines, "\n")
}

// The task files whose links a move re-points beside where the page went
// are in the mover's own commit with the page, nothing left uncommitted;
// those of a place the mover doesn't write in a commit of Zonewiki's.
func TestAMovesTaskLinksLandInTheMoversCommit(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "See [[/main/x]]", false)
	newTestTask(t, ph, cn, "alice", "Mine, see [[/main/x]]", true)
	if err := moveLandingPage(ph, cn, "main/x", "main/x2", func() {}); err != nil {
		t.Fatal(err)
	}
	mover, zonewiki := moveLandingShow(t, cn, "main", 0), moveLandingShow(t, cn, "~/alice/home", 0) // each its space's newest
	if storetest.KeptWhole() {
		mover, zonewiki = x5Show(t, cn, 1), x5Show(t, cn, 0)
	}
	if got := mover; !strings.HasPrefix(got, "Move\n") || !strings.Contains(got, layouttest.TasksFile(layouttest.Main, "team")) || strings.Contains(got, layouttest.Own("alice")) {
		t.Errorf("the mover's commit: %s", got)
	}
	if got := zonewiki; !strings.HasPrefix(got, "Re-point the links to a moved page\n") || !strings.Contains(got, layouttest.TasksFile(layouttest.Own("alice"), "own")) {
		t.Errorf("Zonewiki's commit: %s", got)
	}
	if !strings.Contains(moveLandingFile(cn, layouttest.TasksFile(layouttest.Main, "team")), "[[/main/x2]]") || !strings.Contains(moveLandingFile(cn, layouttest.TasksFile(layouttest.Own("alice"), "own")), "[[/main/x2]]") {
		t.Error("a task's link isn't re-pointed")
	}
	if left := plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})); len(left) != 0 {
		t.Errorf("left uncommitted: %+v", left)
	}
}

// moveLandingDevTask: a dev list of alice's with a task linking the page
// dev/x, and a task "Other" in the main space's team list, all
// committed; the team list's open file.
func moveLandingDevTask(t *testing.T, ph shared.PagesHeld, cn *Content) string {
	t.Helper()
	ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "See [[/dev/x]]")
	data.Set("list", ref)
	if _, err := cn.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, ph, cn, "alice", "Other", false)
	return filepath.Join(cn.Cfg.Data, layouttest.TasksFile(layouttest.Main, "team"))
}

// A move within dev re-points dev's task links in the mover's commit, and
// that commit holds no other place's task files: the main space's closed
// task of a past month, waiting to be filed, stays where it is, and bob,
// outside dev, is told of nothing.
func TestAMovesCommitHoldsNoOtherPlacesTaskFiles(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	team := moveLandingDevTask(t, ph, cn)
	raw := accesstest.File(t, cn.Access, team)
	var tasks []map[string]any
	if err := json.Unmarshal([]byte(raw), &tasks); err != nil {
		t.Fatal(err)
	}
	keep, shut := []map[string]any{}, []map[string]any{}
	for _, x := range tasks {
		if x["title"] == "Other" {
			x["closed_at"] = "2025-01-15T10:00:00"
			shut = append(shut, x)
		} else {
			keep = append(keep, x)
		}
	}
	for f, v := range map[string]any{team: keep, filepath.Join(filepath.Dir(team), "closed.json"): shut} {
		b, _ := json.MarshalIndent(v, "", "  ")
		accesstest.ByHandAt(t, cn.Access, f, string(b)+"\n")
	}
	if err := moveLandingCommit(t, cn, "carol", "Hand edit", filepath.Dir(team)); err != nil {
		t.Fatal(err)
	}
	before := pastContentChangesSay(cn, "bob")
	closedFile := filepath.Join(filepath.Dir(team), "closed.json")
	closed, mainHead := accesstest.File(t, cn.Access, closedFile), ""
	if !storetest.KeptWhole() { // main's repository; one history holds all elsewhere, which the mover's version is read from below
		mainHead = storetest.HeadSHA(t, cn.Store, "main")
	}
	if err := moveLandingPage(ph, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "x9"), func() {}); err != nil {
		t.Fatal(err)
	}
	if mainHead != "" && storetest.HeadSHA(t, cn.Store, "main") != mainHead {
		t.Errorf("the move in dev landed in main:\n%s", moveLandingShow(t, cn, "main", 0))
	}
	if got := accesstest.File(t, cn.Access, closedFile); got != closed {
		t.Errorf("main's closed task was moved:\n%s", got)
	}
	if got := moveLandingShow(t, cn, "dev", 0); strings.Contains(got, "_tasks/lists/team/") || !strings.Contains(got, "dev/_tasks/") {
		t.Errorf("the mover's version:\n%s", got)
	}
	if after := pastContentChangesSay(cn, "bob"); after != before {
		t.Errorf("bob, outside dev, is told:\n%s", strings.TrimPrefix(after, before))
	}
	if !strings.Contains(moveLandingDevList(t, cn), "[[/dev/x9]]") {
		t.Error("dev's task link isn't re-pointed")
	}
}

// moveLandingCommit: user's commit of what accesstest.ByHandAt put at path (a
// file or folder, absolute): accesstest.Commit on git; nothing on the SQLite
// store, where accesstest.ByHandAt landed it already (and path isn't on disk,
// so accesstest.Commit would remove it).
func moveLandingCommit(t *testing.T, cn *Content, user, message, path string) error {
	if storetest.KeptWhole() {
		return nil
	}
	return accesstest.Commit(t, cn.Access, user, message, storetest.FilesIn(t, path)...)
}

// moveLandingDevList: the text of dev's task files (its lists' open
// files), joined.
func moveLandingDevList(t *testing.T, cn *Content) string {
	t.Helper()
	files := x2Glob(t, cn, filepath.Join(cn.Cfg.Data, layouttest.TasksFile(layouttest.Space("dev"), "*")))
	var out string
	for _, f := range files {
		out += moveLandingFile(cn, strings.TrimPrefix(f, cn.Cfg.Data+"/"))
	}
	return out
}

// A task file of another place that can't be read doesn't keep a move's
// own task links from being re-pointed: the mover's read is of the
// places where the pages went alone (the bad file's own links left,
// said). One of those that can't be read leaves their links, said
// (never read as "no tasks").
func TestAMovesTaskLinksAreRepointedPastAnotherPlacesBadFile(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	team := moveLandingDevTask(t, ph, cn)
	accesstest.ByHandAt(t, cn.Access, team, "{not json\n")
	if err := moveLandingCommit(t, cn, "carol", "Break", team); err != nil {
		t.Fatal(err)
	}
	// The bad file's own links can't be looked at: said (linkErrors), the
	// move made.
	if err := moveLandingPage(ph, cn, layouttest.Space("dev", "x"), layouttest.Space("dev", "x9"), func() {}); moveLandingFile(cn, layouttest.Space("dev", "x9.md")) == "" || (err != nil && !strings.Contains(err.Error(), "re-pointed")) {
		t.Fatalf("moved past another place's bad file: %v", err)
	}
	if got := moveLandingDevList(t, cn); !strings.Contains(got, "[[/dev/x9]]") {
		t.Errorf("dev's task link isn't re-pointed: %s", got)
	}
	if moveLandingFile(cn, layouttest.TasksFile(layouttest.Main, "team")) != "{not json\n" {
		t.Error("the bad file is changed")
	}
	devs := x2Glob(t, cn, filepath.Join(cn.Cfg.Data, layouttest.TasksFile(layouttest.Space("dev"), "*")))
	if len(devs) != 1 {
		t.Fatalf("dev's files: %v", devs)
	}
	accesstest.ByHandAt(t, cn.Access, devs[0], "{not json\n")
	if err := moveLandingCommit(t, cn, "carol", "Break dev", devs[0]); err != nil {
		t.Fatal(err)
	}
	if err := moveLandingPage(ph, cn, layouttest.Space("dev", "x9"), layouttest.Space("dev", "x8"), func() {}); err == nil || moveLandingFile(cn, layouttest.Space("dev", "x8.md")) == "" {
		t.Errorf("a bad file where the pages went: %v, page moved %v", err, moveLandingFile(cn, layouttest.Space("dev", "x8.md")) != "")
	}
	if got := moveLandingFile(cn, strings.TrimPrefix(devs[0], cn.Cfg.Data+"/")); got != "{not json\n" {
		t.Errorf("dev's bad file: %q", got)
	}
}

// The links a move re-points in another place's task file land after
// that file's earlier uncommitted change is committed in its writer's
// name: alice's leftover in dev's list is never in Zonewiki's commit.
func TestAMoveRepointsAnotherPlacesTaskFileAfterItsLeftover(t *testing.T) {
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, alice, "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) error {
		data := jsonobj.Obj{}
		data.Set("title", title)
		data.Set("list", ref)
		_, err := cn.CreateTask(alice, data, "Create task")
		return err
	}
	if err := create("See [[/main/x]]"); err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(cn.Cfg.Data, layouttest.Space("dev")) // the list's store, where refuseCommits locks main's
	branchlocktest.Lock(t, dev)
	if err := create("Leftover of alice's"); !pagefiles.WrittenAnyway(err) {
		t.Fatalf("alice's refused write: %v", err)
	}
	branchlocktest.Unlock(t, dev)
	if err := moveLandingPage(ph, cn, "main/x", "main/x9", func() {}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, "dev", "log", "--format=%an", "-S", "Leftover of alice").Stdout); got != "alice" {
		t.Errorf("alice's leftover committed by %q, want alice alone", got)
	}
	if !strings.Contains(moveLandingDevList(t, cn), "[[/main/x9]]") {
		t.Error("dev's task link isn't re-pointed")
	}
}

// A note moved to another store, or appended to a page there, whose commit
// there failed and whose old copy changed meanwhile, so that it stays, is
// made in part and not committed, never made: with a task there, whose link
// to the note the landing re-points, as without.
func TestAMoveAcrossStoresNotCommittedWithItsOldCopyLeftIsSaidSo(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store")
	}
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	alice := access.AsUser("alice")
	for name, do := range map[string]func(ph shared.PagesHeld, cn *Content) error{
		"moved": func(ph shared.PagesHeld, cn *Content) error {
			_, _, err := cn.RenamePageOp(ph, alice, note, "dev/idea", "", yesTo(cn, alice, note, "dev/idea"))
			return err
		},
		"appended": func(ph shared.PagesHeld, cn *Content) error {
			_, _, _, err := cn.AppendQuicknote(ph, alice, note, "dev/x", "Idea", "", appendYesTo(cn, alice, note, "dev/x", "Idea"))
			return err
		},
	} {
		for _, task := range []bool{false, true} {
			cn := testContent(t, map[string]string{note: "# Idea\n", "dev/x": "# X\n", "main/x": "# X\n"})
			cn.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/home"})
			storetest.GitOn(t, cn.Store)
			accesstest.Groups(t, cn.Access, nil, "alice:dev")
			const tasks = "dev/_tasks/tasks.json"
			if task {
				tagRenameKeptTask(t, cn, tasks, "See [[/"+note+"]]")
			}
			across := false
			cn.Steps = func(step store.Step, _ store.Landing) error {
				switch {
				case step == store.StepIntent:
					across = true
				case step == store.StepCommit && across:
					return errors.New("no commit")
				case step == store.StepPart:
					cn.Steps = nil
					return os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(note)+".md"), []byte("# By hand\n"), 0o600)
				}
				return nil
			}
			err := do(sharedtest.HoldPages(t, cn), cn)
			if left := pagefiles.LandingLeftBy(err); !left.InPart || !left.NotCommitted {
				t.Errorf("%s, a task %t: %v; want it made in part, not committed", name, task, err)
			}
			if got := moveLandingFile(cn, note+".md"); got != "# By hand\n" {
				t.Errorf("%s: the note holds %q, want it left", name, got)
			}
			if got := moveLandingFile(cn, tasks); task && (got == "" || strings.Contains(got, note)) {
				t.Errorf("%s: the task's link isn't re-pointed: %s", name, got)
			}
		}
	}
}
