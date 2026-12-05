// Tests of the upgrade to spaces (the upgrade_*.go files), which runs once
// per wiki, at the start that upgrades it, and is frozen but for fixes.

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
)

// oldLayoutWiki: a wiki with git and users as an earlier Zonewiki kept it,
// in format 1, with no space's file (.zone/spaces/): alice (in dev) and
// bob, their pages in private/<user>/, the group dev's in groups/dev/ and
// those of ops (a group nobody is in, owned by bob) in groups/ops/, the
// group qa (owned by alice) with no folder, a folder groups/old/ of no
// group, a removed user's folder private/ghost/; pages, uploads, a
// note, a guide, private and group tasks whose text links the old paths
// and their files (in the main space's _tasks/files/, a deleted task's too),
// links from shared pages and from another user's private page, a file
// directly in private/ and a folder no group can be named as; committed,
// and then uncommitted changes in alice's folder and dev's, a watch file,
// a text left in a conflict and dev's old index files.
func oldLayoutWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+"[group ops]\nowners = bob\n[group qa]\nowners = alice\n")
	if err := os.RemoveAll(wk.StatePath(spaceFilesDir)); err != nil || os.Remove(wk.StatePath(spacesLogName)) != nil {
		t.Fatal("the spaces' files are still there")
	}
	wk.takeSpacesNow()
	files := map[string]string{
		"index.md": "# Home\n\nAlice's plan: [[private/alice/plan]]. The roadmap: [[groups/dev/roadmap]], [r](groups/dev/roadmap.md).\n\n" +
			"![chart](/groups/dev/_assets/chart.png)\n\n```\n[[groups/dev/roadmap]] /groups/dev/_assets/chart.png\n```\n",
		"notes/shared.md":                        "# Shared\n\n[Bob's diary](/page/private/bob/diary)\n",
		"private/alice/index.md":                 "# Private\n\n[[private/alice/plan]]\n",
		"private/alice/plan.md":                  "# Plan\n\n[[private/alice/ideas]], [[groups/dev/roadmap]], [diary](../bob/diary.md)\n\n![p](/private/alice/_assets/photo.png)\n",
		"private/alice/ideas.md":                 "# Ideas\n",
		"private/alice/_assets/photo.png":        "PNG",
		"private/alice/2026-01-02_10-00-00_x.md": "a note\n",
		"private/bob/diary.md":                   "# Diary\n\nAlice's: [[private/alice/plan]]\n",
		"private/ghost/old.md":                   "# Old\n",
		"private/notes.txt":                      "loose\n",
		"groups/dev/index.md":                    "# dev\n",
		"groups/dev/roadmap.md":                  "# Roadmap\n\n![c](/groups/dev/_assets/chart.png)\n",
		"groups/dev/_assets/chart.png":           "PNG",
		"groups/dev/AGENTS.md":                   "# Guide\n",
		"groups/ops/notes.md":                    "# Ops\n",
		"groups/old/notes.md":                    "# Old\n",
		"groups/Bad_Name/x.md":                   "# X\n",
		".zone-format":                           "1\n",
		// The tasks' files, all in the main space's folder as an earlier
		// Zonewiki kept them: alice's task's, dev's, the shared one's, and
		// those of a task deleted for good.
		"_tasks/files/t-alice/_assets/scan.png": "PNG",
		"_tasks/files/t-dev/_assets/spec.txt":   "spec",
		"_tasks/files/t-dev/_assets/old.txt":    "old",
		"_tasks/files/t-shared/_assets/s.txt":   "s",
		"_tasks/files/t-gone/_assets/g.txt":     "g",
	}
	for rel, text := range files {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	writeTasks := func(rel string, tasks ...*Task) {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := taskfiles.Write(p, tasks); err != nil {
			t.Fatal(err)
		}
	}
	writeTasks("private/alice/_tasks/tasks.json", &Task{ID: "t-alice", Title: "Read [[private/alice/plan]]",
		Description: "See ![p](/private/alice/_assets/photo.png) and [[groups/dev/roadmap]]", CreatedAt: "2026-01-02T10:00:00"})
	writeTasks("groups/dev/_tasks/tasks.json", &Task{ID: "t-dev", Title: "Review [[groups/dev/roadmap]]", CreatedAt: "2026-01-02T10:00:00"})
	writeTasks("_tasks/tasks.json", &Task{ID: "t-shared", Title: "See [[groups/dev/roadmap]]", CreatedAt: "2026-01-02T10:00:00"})
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(wk.Cfg.Data, "private", "alice", "older.md")
	if err := os.WriteFile(older, []byte("# Older\n"), 0o666); err != nil || wk.GitCommit("alice", "Save private/alice/older", older) != nil {
		t.Fatal("alice's commit")
	}
	// Uncommitted: alice's edit and new page, a file new in dev's folder.
	for rel, text := range map[string]string{"private/alice/ideas.md": "# Ideas\n\nmore\n", "private/alice/new.md": "# New\n",
		"groups/dev/draft.md": "# Draft\n"} {
		if err := os.WriteFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	state := map[string]string{
		"watch/alice.json": `{"watch": {"private/alice/plan": 1, "groups/dev/": 1, "index": 1}, "seen": {"private/alice/plan": {"at": 1}},` +
			` "mentions": {"groups/dev/roadmap": {"at": 1, "by": "bob"}}}`,
		"drafts/alice/private/alice/plan.json": `{"content": "x"}`,
		"index/groups/dev/pages.idx":           "words of dev's pages",
	}
	for rel, text := range state {
		p := wk.StatePath(filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// beginMove: what a start does before the move's steps (MoveToSpaces): the
// plan, the spaces' files, the pages' texts, alice's save, the journal.
func beginMove(t *testing.T, wk *Wiki) *spacesMove {
	t.Helper()
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil || m.stopped() != nil || wk.writeSpaceFiles(m) != nil || m.newTexts(wk) != nil || wk.saveUncommitted(m) != nil ||
		wk.writeSpacesJournal(m) != nil {
		t.Fatalf("the move's beginning: %v %v", err, m.stopped())
	}
	return m
}

// startMove: what a start does: the format read, then the move.
func startMove(t *testing.T, wk *Wiki) (int, error) {
	t.Helper()
	format, err := wk.checkWikiFormat()
	if err != nil {
		t.Fatal(err)
	}
	return wk.MoveToSpaces(format)
}

// wikiFiles: every file of the wiki but git's, .zone/ too, by its path,
// with a hash of its bytes; and the commit checked out.
func wikiFiles(t *testing.T, wk *Wiki) map[string]string {
	t.Helper()
	out := map[string]string{"HEAD": headSHA(t, wk)}
	for _, f := range []string{"index", "HEAD"} { // git's index, byte for byte and its time, and its ref
		if st, err := os.Stat(filepath.Join(wk.Cfg.Data, ".git", f)); err == nil {
			b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, ".git", f))
			sum := sha256.Sum256(b)
			out[".git/"+f] = hex.EncodeToString(sum[:]) + st.ModTime().String()
		}
	}
	_ = filepath.WalkDir(wk.Cfg.Data, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(wk.Cfg.Data, p)
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			out[filepath.ToSlash(rel)+"/"] = ""
			return nil
		}
		b, _ := os.ReadFile(p)
		sum := sha256.Sum256(b)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return out
}

func sameFiles(t *testing.T, before, after map[string]string) {
	t.Helper()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("%s is new", k)
		}
	}
}

func gitOut(wk *Wiki, args ...string) string { return strings.TrimSpace(wk.RunGit(args...).Stdout) }

// A start of a wiki with users in the earlier layout moves every user's
// and group's folder into spaces/ with all that is in it, re-points the
// links and upload links on every page and in the tasks, and what .zone/
// keeps by a page's path, in two commits by Zonewiki, the folders moved
// with the format, then the links (alice's uncommitted text committed
// first, in her name); what can be no
// place stays, and a second start does nothing.
func TestMoveToSpaces(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	before := gitOut(wk, "rev-parse", "HEAD")
	format, err := startMove(t, wk)
	if err != nil || format != spacesFormat {
		t.Fatalf("the move: %d, %v", format, err)
	}
	data := wk.Cfg.Data
	for _, rel := range []string{"spaces/~/alice/index.md", "spaces/~/alice/plan.md", "spaces/~/alice/_assets/photo.png",
		"spaces/~/alice/2026-01-02_10-00-00_x.md", "spaces/~/alice/new.md", "spaces/~/alice/_tasks/tasks.json", "spaces/~/bob/diary.md",
		"spaces/~/ghost/old.md", "spaces/dev/roadmap.md", "spaces/dev/_assets/chart.png", "spaces/dev/AGENTS.md", "spaces/dev/draft.md",
		"spaces/dev/_tasks/tasks.json", "spaces/ops/notes.md", "private/notes.txt", "groups/Bad_Name/x.md"} {
		if !Exists(filepath.Join(data, filepath.FromSlash(rel))) {
			t.Errorf("%s isn't there", rel)
		}
	}
	for _, rel := range []string{"private/alice", "private/bob", "private/ghost", "groups/dev", "groups/ops"} {
		if Exists(filepath.Join(data, rel)) {
			t.Errorf("%s is still there", rel)
		}
	}
	if got := fileText(t, filepath.Join(data, "spaces/~/alice/ideas.md")); got != "# Ideas\n\nmore\n" {
		t.Errorf("alice's uncommitted text: %q", got)
	}
	texts := map[string][]string{
		"index.md": {"[[spaces/~/alice/plan|", "[[spaces/dev/roadmap|", "[r](spaces/dev/roadmap.md)", "![chart](/spaces/dev/_assets/chart.png)",
			"```\n[[groups/dev/roadmap]] /groups/dev/_assets/chart.png\n```"},
		"notes/shared.md":         {"(/page/spaces/~/bob/diary)"},
		"spaces/~/alice/plan.md":  {"[[spaces/~/alice/ideas]]", "[[spaces/dev/roadmap]]", "[diary](../bob/diary.md)", "(/spaces/~alice/_assets/photo.png)"},
		"spaces/~/alice/index.md": {"[[spaces/~/alice/plan]]"},
		"spaces/~/bob/diary.md":   {"[[spaces/~/alice/plan|"},
		"spaces/dev/roadmap.md":   {"(/spaces/dev/_assets/chart.png)"},
	}
	for rel, wants := range texts {
		got := fileText(t, filepath.Join(data, filepath.FromSlash(rel)))
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s doesn't hold %q:\n%s", rel, want, got)
			}
		}
	}
	tasks := openByID(wk, "alice")
	if a := tasks["t-alice"]; a == nil || a.Title != "Read [[spaces/~/alice/plan]]" ||
		!strings.Contains(a.Description, "(/spaces/~alice/_assets/photo.png)") || !strings.Contains(a.Description, "[[spaces/dev/roadmap") {
		t.Errorf("alice's task: %+v", a)
	}
	if d := tasks["t-dev"]; d == nil || d.Title != "Review [[spaces/dev/roadmap]]" {
		t.Errorf("dev's task: %+v", d)
	}
	// Each task's files went to its space; the shared task's stay, and so
	// do those of no task, seen by no one.
	for rel, there := range map[string]bool{"spaces/~/alice/_tasks/files/t-alice/_assets/scan.png": true,
		"spaces/dev/_tasks/files/t-dev/_assets/spec.txt": true, "spaces/dev/_tasks/files/t-dev/_assets/old.txt": true,
		"_tasks/files/t-shared/_assets/s.txt": true, "_tasks/files/t-gone/_assets/g.txt": true,
		"_tasks/files/t-alice": false, "_tasks/files/t-dev": false} {
		if Exists(filepath.Join(data, filepath.FromSlash(rel))) != there {
			t.Errorf("%s there: %v", rel, !there)
		}
	}
	for rel, who := range map[string][]string{"spaces/~/alice/_tasks/files/t-alice/_assets/scan.png": {"alice"},
		"spaces/dev/_tasks/files/t-dev/_assets/spec.txt": {"alice"}, "_tasks/files/t-shared/_assets/s.txt": {"alice", "bob"},
		"_tasks/files/t-gone/_assets/g.txt": nil} {
		for _, u := range []string{"alice", "bob"} {
			if got := wk.CanSeePath(AsUser(u), rel); got != slices.Contains(who, u) {
				t.Errorf("%s sees %s: %v", u, rel, got)
			}
		}
	}
	// What the history holds of them in the main space's folder from before
	// is no one's: every task's files lay there, whatever its space. In a
	// space's folder it is that space's.
	for rel, who := range map[string][]string{"_tasks/files/t-alice/_assets/scan.png": nil, "_tasks/files/t-dev/_assets/spec.txt": nil,
		"_tasks/files/t-shared/_assets/s.txt": nil, "_tasks/files/t-gone/_assets/g.txt": nil,
		"spaces/dev/_tasks/files/t-dev/_assets/spec.txt": {"alice"}, "spaces/~/alice/_tasks/files/t-alice/_assets/scan.png": {"alice"}} {
		for _, u := range []string{"alice", "bob"} {
			if got := wk.CanSeeInHistory(AsUser(u), rel); got != slices.Contains(who, u) {
				t.Errorf("%s reads the past of %s: %v", u, rel, got)
			}
		}
	}
	// Two commits by Zonewiki, after alice's own and Zonewiki's of dev's
	// new draft: the folders moved, with the format in it, then the links.
	log := strings.Split(gitOut(wk, "log", "--format=%an|%s", before+"..HEAD"), "\n")
	if !slices.Equal(log, []string{"Zonewiki|Re-point links, list names and pins to the folders in spaces/",
		"Zonewiki|Move the users' and the groups' folders into spaces/", "Zonewiki|Save groups/dev/draft", "alice|Save 2 files in private/alice"}) {
		t.Errorf("the commits: %q", log)
	}
	for commit, wants := range map[string][]string{"HEAD~1": {".zone-format", "spaces/~/alice/plan.md", "private/alice/plan.md", "spaces/dev/draft.md",
		"_tasks/files/t-dev/_assets/spec.txt", "spaces/dev/_tasks/files/t-dev/_assets/spec.txt", "spaces/~/alice/_tasks/files/t-alice/_assets/scan.png"},
		"HEAD": {"spaces/~/alice/plan.md", "index.md", "_tasks/tasks.json"}} {
		changed := gitOut(wk, "show", "--no-renames", "--name-only", "--format=", commit)
		for _, want := range wants {
			if !slices.Contains(strings.Split(changed, "\n"), want) {
				t.Errorf("%s doesn't hold %s: %s", commit, want, changed)
			}
		}
	}
	if got := fileText(t, wk.formatPath()); got != "2\n" {
		t.Errorf(".zone-format says %q", got)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
	// .zone/ follows.
	w := wk.WatchesOf("alice")
	for _, key := range []string{"spaces/~/alice/plan", "spaces/dev/", "index"} {
		if _, ok := w.Watch[key]; !ok {
			t.Errorf("alice doesn't watch %s: %v", key, w.Watch)
		}
	}
	if _, ok := w.Seen["spaces/~/alice/plan"]; !ok {
		t.Errorf("what alice saw: %v", w.Seen)
	}
	if _, ok := w.Mentions["spaces/dev/roadmap"]; !ok {
		t.Errorf("alice's mentions: %v", w.Mentions)
	}
	if !Exists(wk.StatePath("drafts", "alice", "spaces", "~", "alice", "plan.json")) || Exists(wk.StatePath("drafts", "alice", "private")) {
		t.Error("the text left in a conflict didn't follow its page")
	}
	if Exists(wk.StatePath("index", "groups")) || Exists(wk.spacesJournal()) {
		t.Error("the old index or the journal is still there")
	}
	// Who sees what: ops, which nobody is in, is its owner bob's, whom its
	// space's file names as its owner.
	sees := map[string][]string{"spaces/~/alice/plan": {"alice"}, "spaces/~/bob/diary": {"bob"}, "spaces/dev/roadmap": {"alice"},
		"spaces/~/ghost/old": nil, "spaces/ops/notes": {"bob"}, "private/notes": nil, "notes/shared": {"alice", "bob"}}
	for slug, who := range sees {
		for _, u := range []string{"alice", "bob"} {
			if got := wk.CanSee(AsUser(u), slug); got != slices.Contains(who, u) {
				t.Errorf("%s sees %s: %v", u, slug, got)
			}
		}
	}
	if a := tasks["t-alice"]; a == nil || !wk.CanSeeTask(AsUser("alice"), a) || wk.CanSeeTask(AsUser("bob"), a) {
		t.Error("alice's task isn't hers alone")
	}
	if d := tasks["t-dev"]; d == nil || wk.CanSeeTask(AsUser("bob"), d) {
		t.Error("dev's task is seen by bob")
	}
	// A second start does nothing.
	head := headSHA(t, wk)
	if format, err := startMove(t, wk); format != spacesFormat || err != nil || headSHA(t, wk) != head {
		t.Errorf("a second start: %d, %v, %s", format, err, gitOut(wk, "log", "-2", "--format=%s"))
	}
}

// What would make the move wrong stops the start with what to rename, and
// changes nothing.
func TestMoveToSpacesStops(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, make, want string
	}{
		{"a spaces of its own", "spaces/x.md", "spaces/x.md is the wiki's own"},
		{"a shared folder in spaces of a group's name", "spaces/vienna/office.md", "spaces/vienna is the wiki's own"},
		{"due: a page in both places", "spaces/~/alice/plan.md", "private/alice/ and spaces/~/alice/ both hold plan.md"},
		{"due: task files in both places", "spaces/dev/_tasks/tasks.json", "groups/dev/_tasks/ and spaces/dev/_tasks/ both hold tasks"},
		{"due: a page in spaces of its own", "spaces/notes.md", "spaces/notes.md is the wiki's own"},
		{"a page named spaces", "spaces.md", "the page spaces.md would be seen by no one"},
		{"a page named private", "Private.md", "the page Private.md would be seen by no one"},
		{"private in another case", "Private/carol/x.md", "Private is private in another case: rename it to private"},
		{"a user's folder in another case", "private/Carol/x.md", "private/Carol/ is spelled in another case than Zonewiki spells a folder's name: rename it to private/carol/"},
		{"a folder of a name spaces keeps", "groups/admins/x.md", "groups/admins/ would be the folder of a group named admins"},
		{"a group of a name spaces keeps", "", "the group main has a name spaces/ keeps for itself"},
		{"a group called shared", "", "the group shared has a name spaces/ keeps for itself"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := oldLayoutWiki(t)
			if strings.HasPrefix(c.name, "due: ") {
				if err := os.WriteFile(wk.spacesDue(), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.make != "" {
				writeTestPage(t, wk, c.make)
			} else {
				group := "main"
				if g, ok := strings.CutPrefix(c.name, "a group called "); ok {
					group = g
				}
				wk.Settings().Users["bob"].Groups = []string{group}
				wk.Settings().JoinGroups()
			}
			before := wikiFiles(t, wk)
			if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "Rename what is named") {
				t.Errorf("the start: %v", err)
			}
			sameFiles(t, before, wikiFiles(t, wk))
			lines, err := wk.SpacesMoveDryRun()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the dry run: %v, %q", err, lines)
			}
		})
	}
}

// zonewiki upgrade --dry-run says what the start would do, and changes
// nothing: not the files, not .zone/, not the history.
func TestMoveToSpacesDryRun(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	before := wikiFiles(t, wk)
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(lines, "\n")
	for _, want := range []string{"private/alice/ to spaces/~/alice/ (alice's)", "private/ghost/ to spaces/~/ghost/ (no such user: seen by no one until a user named ghost is added)",
		"groups/dev/ to spaces/dev/ (the group dev's", "groups/ops/ to spaces/ops/", "in alice's name, the 2 files",
		"as Zonewiki's, in a commit of its own, the 1 file elsewhere",
		"index.md", "spaces/~/alice/plan.md", "private/notes.txt", "groups/Bad_Name", "format 2"} {
		if !strings.Contains(said, want) {
			t.Errorf("the dry run doesn't say %q:\n%s", want, said)
		}
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// comparable: what the wiki holds, but what differs between two wikis
// made alike (the settings file's hashes, the usage counts by the day,
// git's index and HEAD).
func comparable(t *testing.T, wk *Wiki) map[string]string {
	t.Helper()
	files := wikiFiles(t, wk)
	for k := range files {
		if k == "HEAD" || k == ".zone/config" || k == ".zone/spaces.log" || strings.HasPrefix(k, ".zone/usage") || strings.HasPrefix(k, ".git/") {
			delete(files, k)
		}
	}
	return files
}

// sameAsWhole: wk, moved by starts that stopped, is as whole, moved by one
// that didn't: its files, its history (each commit's author and subject),
// nothing uncommitted, no journal.
func sameAsWhole(t *testing.T, wk, whole *Wiki) {
	t.Helper()
	sameFiles(t, comparable(t, whole), comparable(t, wk))
	if a, b := gitOut(wk, "log", "--format=%an|%s"), gitOut(whole, "log", "--format=%an|%s"); a != b {
		t.Errorf("the history:\n%s\nnot as\n%s", a, b)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
	if Exists(wk.spacesJournal()) {
		t.Error("the journal is still there")
	}
}

// formatGuards: whenever something lies in spaces/ because of the move,
// .zone-format on disk says 2, so no Zonewiki that knows only the earlier
// layout serves it.
func formatGuards(t *testing.T, wk *Wiki, when string) {
	t.Helper()
	if Exists(filepath.Join(wk.Cfg.Data, "spaces")) && fileText(t, wk.formatPath()) != "2\n" {
		t.Errorf("%s: spaces/ holds what moved and .zone-format says %q", when, fileText(t, wk.formatPath()))
	}
}

// A start killed at any point of the move (after its journal, after each
// step: the format on disk, the spaces' files, the folders, the tasks'
// files, the move's commit, the pages, the tasks, .zone/, the links'
// commit before the journal is removed; half-way through the folders, and
// through a task's files; inside each commit, after git's add; after each
// commit, before the journal notes it; inside the format's write, its
// file not yet in place) goes on at the next start to what
// a start that wasn't killed makes, in the same two commits; .zone-format
// on disk says 2 all along once anything lies in spaces/.
func TestMoveToSpacesResumesAtEveryPoint(t *testing.T) {
	t.Parallel()
	whole := oldLayoutWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	steps := len(whole.spacesSteps(&spacesMove{}))
	commitAt := map[int]int{4: movedCommit, 8: linksCommit} // the steps that commit
	for k := 0; k <= steps; k++ {
		for _, extra := range []string{"", "one folder", "one task's files", "git add", "not noted", "format cut off"} {
			_, commits := commitAt[k]
			_, committed := commitAt[k-1]
			if extra == "one folder" && k != 2 || extra == "one task's files" && k != 3 || extra == "git add" && !commits || extra == "not noted" && !committed ||
				extra == "format cut off" && k != 0 {
				continue
			}
			t.Run(strconv.Itoa(k)+" steps "+extra, func(t *testing.T) {
				wk := oldLayoutWiki(t)
				m := beginMove(t, wk)
				for i, step := range wk.spacesSteps(m)[:k] {
					if err := step(); err != nil {
						t.Fatalf("step %d: %v", i, err)
					}
					formatGuards(t, wk, "after step "+strconv.Itoa(i))
				}
				switch extra {
				case "one folder":
					first := m.Folders[0]
					_ = os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, first.To)), 0o777)
					if err := os.Rename(filepath.Join(wk.Cfg.Data, first.From), filepath.Join(wk.Cfg.Data, first.To)); err != nil {
						t.Fatal(err)
					}
				case "one task's files":
					from, to := wk.taskFilesMove("t-dev", m.TaskFiles["t-dev"])
					_ = os.MkdirAll(filepath.Join(to, "_assets"), 0o777)
					if err := os.Rename(filepath.Join(from, "_assets", "spec.txt"), filepath.Join(to, "_assets", "spec.txt")); err != nil {
						t.Fatal(err)
					}
				case "format cut off": // atomicfile's temporary file, written and not renamed
					if err := os.WriteFile(wk.formatPath()+".tmp-12345", []byte("2\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				case "not noted":
					if commitAt[k-1] == movedCommit {
						m.Commit = ""
					}
					m.Linked = ""
					if err := wk.writeSpacesJournal(m); err != nil {
						t.Fatal(err)
					}
				case "git add":
					var rels []string
					for _, p := range wk.spacesCommits(m)[commitAt[k]].paths {
						rel, _ := wk.WikiRel(p)
						rels = append(rels, rel)
					}
					if r := wk.RunGit(append([]string{"add", "-A", "--"}, rels...)...); r.Code != 0 {
						t.Fatalf("git add: %s", r.Stderr)
					}
				}
				formatGuards(t, wk, "killed")
				if format, err := startMove(t, wk); err != nil || format != spacesFormat {
					t.Fatalf("the start after: %d, %v", format, err)
				}
				sameAsWhole(t, wk, whole)
			})
		}
	}
}

// A commit that fails (git's lock taken, a hook that refuses) stops the
// start with the move made, .zone-format saying 2 on disk and the journal
// kept; the next start commits it. One killed after the format was written
// and before the commit goes on too: the journal, not the number on disk,
// says a move is under way.
func TestMoveToSpacesResumesAFailedCommit(t *testing.T) {
	t.Parallel()
	whole := oldLayoutWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	wk := oldLayoutWiki(t)
	beginMove(t, wk) // alice's save made: the lock is for the move's commit
	lock := filepath.Join(wk.Cfg.Data, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "the move can't be committed") {
		t.Fatalf("with git's lock taken: %v", err)
	}
	if fileText(t, wk.formatPath()) != "2\n" || !Exists(wk.spacesJournal()) || Exists(filepath.Join(wk.Cfg.Data, "private", "bob")) {
		t.Errorf("after the failed commit: format %q, journal %v", fileText(t, wk.formatPath()), Exists(wk.spacesJournal()))
	}
	if lines, err := wk.SpacesMoveDryRun(); err != nil || !strings.Contains(strings.Join(lines, "\n"), "stopped half-way") {
		t.Errorf("the dry run then: %q %v", lines, err)
	}
	os.Remove(lock)
	if format, err := startMove(t, wk); err != nil || format != spacesFormat {
		t.Fatalf("the start after: %d, %v", format, err)
	}
	sameAsWhole(t, wk, whole)
}

// A page changed between a start that stopped and the next (by hand) isn't
// written over with the journal's text: that start stops and names it, and
// the one after keeps the change and finishes the move.
func TestMoveToSpacesKeepsAnEditBetweenStarts(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:3] { // the format, the spaces' files, the folders
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	idx := filepath.Join(wk.Cfg.Data, "index.md")
	edited := fileText(t, idx) + "\nA LATER EDIT\n"
	if err := os.WriteFile(idx, []byte(edited), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "index.md changed since the move into spaces/ began") {
		t.Fatalf("the start: %v", err)
	}
	if fileText(t, idx) != edited {
		t.Fatal("the edit is written over")
	}
	if format, err := startMove(t, wk); err != nil || format != spacesFormat || fileText(t, idx) != edited {
		t.Fatalf("the start after: %d, %v", format, err)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
	if !strings.Contains(fileText(t, filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "plan.md")), "[[spaces/~/alice/ideas]]") {
		t.Error("the other pages aren't re-pointed")
	}
}

// The first users come with a change of the settings while private/ holds
// folders; alice writes a private page in spaces/~/alice/ before the next
// start, which moves her old folder into it, file by file. A path in both
// stops it, naming the path.
func TestMoveToSpacesAfterUsersCame(t *testing.T) {
	t.Parallel()
	for _, collide := range []bool{false, true} {
		wk := oldLayoutWiki(t)
		users := wk.Settings().Users
		wk.Settings().Users = nil
		wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
		wk.Settings().Users = users
		if !Exists(wk.spacesDue()) || fileText(t, wk.formatPath()) != "2\n" || gitOut(wk, "show", "HEAD:.zone-format") != "2" {
			t.Fatal("the move isn't marked as due, or the format isn't 2 at once")
		}
		writeTestPage(t, wk, "spaces/~/alice/new-here.md")
		if collide {
			writeTestPage(t, wk, "spaces/~/alice/plan.md")
		}
		_, err := startMove(t, wk)
		if collide {
			if err == nil || !strings.Contains(err.Error(), "private/alice/ and spaces/~/alice/ both hold plan.md") {
				t.Errorf("a path in both: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("the start: %v", err)
		}
		for _, rel := range []string{"spaces/~/alice/new-here.md", "spaces/~/alice/plan.md", "spaces/~/alice/_tasks/tasks.json"} {
			if !Exists(filepath.Join(wk.Cfg.Data, rel)) {
				t.Errorf("%s isn't there", rel)
			}
		}
		if Exists(filepath.Join(wk.Cfg.Data, "private", "alice")) || Exists(wk.spacesDue()) {
			t.Error("the old folder or the mark is still there")
		}
	}
}

// noshare's folders follow: a user's folder to its place, private/ and
// groups/ whole to spaces/ whole (the folders of users and groups made
// later too: never fewer hidden than before).
func TestMoveToSpacesNoshare(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	wk.Settings().NoshareFolder = []string{"private/", "groups/", "private/alice/"}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"spaces/~/bob/diary", "spaces/dev/roadmap", "spaces/~/alice/plan", "spaces/~/carol/later"} {
		if !wk.IsNoshare(slug) {
			t.Errorf("%s is shown in sharing mode", slug)
		}
	}
	if wk.IsNoshare("notes/shared") {
		t.Error("a shared page is hidden in sharing mode")
	}
}

// A link named private or groups (at the top, or inside them) is never
// followed: what it leads to stays where it is, and the link too.
func TestMoveToSpacesLeavesLinks(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "carol"), 0o777); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "notes/x.md")
	if err := os.Symlink(filepath.Join(outside, "carol"), filepath.Join(wk.Cfg.Data, "private", "dave")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wk.Cfg.Data, "Groups")); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if Exists(filepath.Join(wk.Cfg.Data, "spaces", "~", "dave")) || Exists(filepath.Join(wk.Cfg.Data, "spaces", "carol")) ||
		!Exists(filepath.Join(outside, "carol")) {
		t.Error("a link was followed")
	}
	if st, err := os.Lstat(filepath.Join(wk.Cfg.Data, "private", "dave")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link inside private/ didn't stay")
	}
}

// A relative link from a moved page, or a shared one, to an upload of a
// moved folder is re-pointed to where the upload is now.
func TestMoveToSpacesRelativeUploadLinks(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	for rel, text := range map[string]string{"private/alice/rel.md": "![q](../../groups/dev/_assets/chart.png) ![p](_assets/photo.png)\n",
		"notes/rel.md": "![q](../groups/dev/_assets/chart.png)\n"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "rel.md")); got != "![q](../../dev/_assets/chart.png) ![p](_assets/photo.png)\n" {
		t.Errorf("alice's page: %q", got)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "notes", "rel.md")); got != "![q](../spaces/dev/_assets/chart.png)\n" {
		t.Errorf("the shared page: %q", got)
	}
}

// Without users nothing moves, and a new wiki is noted as the first
// format; a wiki that gets its first users with nothing to move is noted
// as spacesFormat at once, one with something to move is moved at its next
// start; a new wiki with users goes straight to spacesFormat.
func TestMoveToSpacesFormats(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	coming := &Settings{Users: wk.Settings().Users, Owners: wk.Settings().Owners}
	wk.Settings().Users = nil
	before := wikiFiles(t, wk)
	if format, err := startMove(t, wk); format != 1 || err != nil {
		t.Errorf("without users: %d, %v", format, err)
	}
	sameFiles(t, before, wikiFiles(t, wk))
	wk.usersCame(wk.Settings(), coming, nil)
	after := wikiFiles(t, wk)
	if after[".zone/spaces-move-due"] == "" || fileText(t, wk.formatPath()) != "2\n" {
		t.Error("the move isn't marked as due, or the format isn't 2")
	}
	for _, k := range []string{".zone/spaces-move-due", ".zone-format", "HEAD", ".git/index", ".git/HEAD"} {
		delete(after, k)
		delete(before, k)
	}
	// The spaces' files of the groups' folders that move, and the main
	// space's, written as the users come; none for qa, which has no folder,
	// nor for old, of no group.
	for name, want := range map[string]string{"main": "everyone:writes, admins:owns", "dev": "@dev:writes", "ops": "@ops:writes, bob:owns"} {
		if got := fileText(t, wk.StatePath(spaceFilesDir, name)); got != "members = "+want+"\n" {
			t.Errorf("%s's file as the users came: %q", name, got)
		}
	}
	if Exists(wk.StatePath(spaceFilesDir, "qa")) || Exists(wk.StatePath(spaceFilesDir, "old")) {
		t.Error("qa, with no folder, or old, of no group, got a space")
	}
	for k := range after {
		if strings.HasPrefix(k, ".zone/spaces/") || k == ".zone/spaces.log" {
			delete(after, k)
			delete(before, k)
		}
	}
	sameFiles(t, before, after) // the next start moves them

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	fresh := testWiki(t, nil)
	fresh.Cfg.GitEnabled = true
	fresh.GitSetup()
	fresh.noteWikiFormat(0)
	if got := fileText(t, fresh.formatPath()); got != "1\n" {
		t.Errorf("a new wiki without users: %q", got)
	}
	fresh.usersCame(fresh.Settings(), &Settings{Users: map[string]*User{"alice": {Name: "alice"}}}, nil)
	if got := fileText(t, fresh.formatPath()); got != "2\n" || gitOut(fresh, "status", "--porcelain") != "" {
		t.Errorf("its first users: %q", got)
	}

	born := testWiki(t, nil)
	born.Cfg.GitEnabled = true
	born.GitSetup()
	withUsers(t, born, "alice")
	if format, err := startMove(t, born); format != spacesFormat || err != nil || fileText(t, born.formatPath()) != "2\n" {
		t.Errorf("a new wiki with users: %d, %v", format, err)
	}
	if got := gitOut(born, "log", "-1", "--format=%s"); got != "Note the format of the wiki's files" {
		t.Errorf("its commit: %q", got)
	}
}

// layoutWiki: a wiki with git and the users alice (in dev) and bob, the
// files given (path → text) written before its first start, and
// .zone-format saying format ("": none).
func layoutWiki(t *testing.T, format string, files ...string) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := configWiki(t, "[user alice]\npassword = "+HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+HashPassword("bob-pw")+"\n")
	if format != "" {
		files = append(files, ".zone-format", format+"\n")
	}
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// A start never refuses or moves a wiki in the layout of spaces/ already,
// however it got there: what lies in spaces/ stays, and the wiki is noted
// as spacesFormat; what lies in private/ and groups/ beside it stays where
// it is, no one's. Only a wiki in the earlier layout is moved: one in
// format 1 with folders in private/ or groups/, or one without
// .zone-format that has such folders and nothing in spaces/ (a wiki served
// before the format file, which came after private folders).
func TestMoveToSpacesLeavesTheNewLayout(t *testing.T) {
	t.Parallel()
	newPages := []string{"spaces/~/alice/plan.md", "# Plan\n", "spaces/dev/roadmap.md", "# Roadmap\n", "spaces/~/ghost/x.md", "# X\n"}
	for _, c := range []struct {
		name, format string
		files        []string
		want         int
	}{
		{"a new wiki whose spaces/ was filled before its first start", "", newPages, spacesFormat},
		{"a wiki in format 1 with a spaces/ that gets users", "1", newPages, spacesFormat},
		{"a page named so with nothing to move", "1", append(slices.Clone(newPages), "spaces.md", "# S\n", "private/notes.txt", "x\n"), spacesFormat},
		{"format 2 with private/ and groups/ beside", "2", append(slices.Clone(newPages), "private/alice/left.md", "# L\n", "groups/dev/left.md", "# L\n"), spacesFormat},
		{"no format, spaces/ filled, private/ beside", "", append(slices.Clone(newPages), "private/bob/left.md", "# L\n", "groups/ops/left.md", "# L\n"), spacesFormat},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := layoutWiki(t, c.format, c.files...)
			before := wikiFiles(t, wk)
			format, err := startMove(t, wk)
			if err != nil || format != c.want {
				t.Fatalf("the start: %d, %v", format, err)
			}
			after := wikiFiles(t, wk)
			for k, v := range before {
				if k != "HEAD" && k != ".zone-format" && !strings.HasPrefix(k, ".git/") && after[k] != v {
					t.Errorf("%s changed", k)
				}
			}
			if got := fileText(t, wk.formatPath()); got != "2\n" {
				t.Errorf(".zone-format says %q", got)
			}
			if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
				t.Errorf("not committed: %q", got)
			}
			if !wk.CanSee(AsUser("alice"), "spaces/~/alice/plan") || wk.CanSee(AsUser("bob"), "spaces/dev/roadmap") ||
				wk.CanSee(AsUser("alice"), "private/alice/left") {
				t.Error("who sees what isn't the layout's rule")
			}
			head := headSHA(t, wk)
			if format, err := startMove(t, wk); format != spacesFormat || err != nil || headSHA(t, wk) != head {
				t.Errorf("a second start: %d, %v", format, err)
			}
		})
	}
	// Users that come with a change of the settings to a wiki with a spaces/
	// and nothing to move: noted at once.
	wk := layoutWiki(t, "1", newPages...)
	users := wk.Settings().Users
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	if got := fileText(t, wk.formatPath()); got != "2\n" {
		t.Errorf("by the settings: %q", got)
	}
}

// A wiki without .zone-format whose users' folders are in private/ and
// nothing in spaces/ is one an earlier Zonewiki served before it wrote the
// format file: its folders move.
func TestMoveToSpacesTakesAWikiFromBeforeTheFormatFile(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "", "private/alice/plan.md", "# Plan\n", "groups/dev/roadmap.md", "# Roadmap\n", "index.md", "[[private/alice/plan]]\n")
	if format, err := startMove(t, wk); err != nil || format != spacesFormat {
		t.Fatalf("the start: %d, %v", format, err)
	}
	if !Exists(filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "plan.md")) || !Exists(filepath.Join(wk.Cfg.Data, "spaces", "dev", "roadmap.md")) {
		t.Error("not moved")
	}
}

// usersCameWiki: oldLayoutWiki whose users came with a change of the
// settings (the move marked as due), and alice then wrote
// spaces/~/alice/new-here.md, committed in her name, as a save does.
func usersCameWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := oldLayoutWiki(t)
	users := wk.Settings().Users
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	wk.Settings().Users = users
	writeTestPage(t, wk, "spaces/~/alice/new-here.md")
	if err := wk.GitCommit("alice", "Create spaces/~/alice/new-here", filepath.Join(wk.Cfg.Data, "spaces/~/alice/new-here.md")); err != nil {
		t.Fatal(err)
	}
	return wk
}

// With users in effect nothing is written under spaces/ while .zone-format
// says an earlier format: the first users that come while Zonewiki runs
// bring format 2 at once, on disk and in the history, whatever is to move.
func TestMoveToSpacesUsersCameWritesTheFormat(t *testing.T) {
	t.Parallel()
	for _, files := range [][]string{nil, {"spaces/vienna/office.md", "# O\n"}} {
		wk := layoutWiki(t, "1", append([]string{"private/alice/diary.md", "# D\n"}, files...)...)
		users := wk.Settings().Users
		wk.Settings().Users = nil
		wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
		if fileText(t, wk.formatPath()) != "2\n" || gitOut(wk, "show", "HEAD:.zone-format") != "2" {
			t.Errorf("%v: format %q", files, fileText(t, wk.formatPath()))
		}
		wk.Settings().Users = users
		if _, err := startMove(t, wk); len(files) > 0 && (err == nil || !strings.Contains(err.Error(), "spaces/vienna is the wiki's own")) {
			t.Errorf("what lay in spaces/ when the users came: %v", err)
		}
	}
}

// A start killed inside a step goes on: inside the merge (after some files
// of a folder moved into a place's folder there, its _tasks/ among them),
// half-way through the pages, inside the tasks' rewrite, inside .zone/'s
// step; each to the same tree and history as a start that wasn't killed.
func TestMoveToSpacesResumesInsideASteps(t *testing.T) {
	t.Parallel()
	whole := usersCameWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"merge", "pages", "tasks", "state"} {
		t.Run(at, func(t *testing.T) {
			wk := usersCameWiki(t)
			m := beginMove(t, wk)
			steps := wk.spacesSteps(m)
			run := func(n int) {
				for i, step := range steps[:n] {
					if err := step(); err != nil {
						t.Fatalf("step %d: %v", i, err)
					}
				}
			}
			switch at {
			case "merge":
				run(2)
				for _, rel := range []string{"2026-01-02_10-00-00_x.md", "_assets/photo.png", "_tasks/tasks.json"} {
					to := filepath.Join(wk.Cfg.Data, "spaces/~/alice", rel)
					_ = os.MkdirAll(filepath.Dir(to), 0o777)
					if err := os.Rename(filepath.Join(wk.Cfg.Data, "private/alice", rel), to); err != nil {
						t.Fatal(err)
					}
				}
			case "pages":
				run(5)
				for i, rel := range SortedKeys(m.Pages) {
					if i%2 == 0 {
						_ = WriteText(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)), m.Pages[rel])
					}
				}
			case "tasks":
				run(7)
				wk.RunGit("checkout", "--", "_tasks/tasks.json") // that file not re-pointed yet
			case "state":
				run(7)
				wk.watchesToSpaces(m)
			}
			for i := 0; i < 2; i++ { // a second start, should the first stop
				if _, err := startMove(t, wk); err == nil {
					break
				} else if i == 1 {
					t.Fatalf("the start after: %v", err)
				}
			}
			sameAsWhole(t, wk, whole)
		})
	}
}

// A merge that a file stops (one that came where a file goes, after the
// plan) says so, and goes on once it is gone; a kill after the commit and
// a hand edit then leave the edit as ordinary uncommitted work, not a
// second commit of the move.
func TestMoveToSpacesMendedAndAfterTheCommit(t *testing.T) {
	t.Parallel()
	wk := usersCameWiki(t)
	m := beginMove(t, wk)
	_ = wk.spacesSteps(m)[0]()
	blocker := filepath.Join(wk.Cfg.Data, "spaces/~/alice/plan.md")
	_ = os.MkdirAll(filepath.Join(blocker, "x"), 0o777)
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "plan.md") {
		t.Errorf("with a file in the way: %v", err)
	}
	_ = os.RemoveAll(blocker)
	if _, err := startMove(t, wk); err != nil {
		t.Errorf("after: %v", err)
	}

	wk = oldLayoutWiki(t)
	m = beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:9] {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	idx := filepath.Join(wk.Cfg.Data, "index.md")
	_ = os.WriteFile(idx, []byte(fileText(t, idx)+"\nhand edit\n"), 0o666)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(gitOut(wk, "log", "--format=%s"), "Move the users' and the groups' folders into spaces/"); n != 1 || Exists(wk.spacesJournal()) {
		t.Errorf("%d commits of the move", n)
	}
	if !strings.Contains(gitOut(wk, "status", "--porcelain"), "index.md") {
		t.Error("the hand edit is committed")
	}
}

// What alice has uncommitted in her place's folder that is there already
// is committed first in her name; her home there as Zonewiki made it
// gives way to her old one; a home she changed is a path in both.
func TestMoveToSpacesMergesHersAsHers(t *testing.T) {
	t.Parallel()
	wk := usersCameWiki(t)
	p := filepath.Join(wk.Cfg.Data, "spaces/~/alice/new-here.md")
	_ = os.WriteFile(p, []byte("# P\n\nalice's unsaved private words\n"), 0o666)
	home := filepath.Join(wk.Cfg.Data, "spaces/~/alice/index.md")
	_ = os.WriteFile(home, []byte(privateHomeText), 0o666)
	_ = wk.GitCommit("alice", "Create spaces/~/alice/index", home)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if who := gitOut(wk, "log", "-1", "--format=%an", "--", "spaces/~/alice/new-here.md"); who != "alice" {
		t.Errorf("her text is committed by %q", who)
	}
	if got := fileText(t, home); got == privateHomeText || !strings.Contains(got, "[[spaces/~/alice/plan]]") {
		t.Errorf("her home: %q", got)
	}

	wk = usersCameWiki(t)
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, "spaces/~/alice/index.md"), []byte("# Mine now\n"), 0o666)
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "both hold index.md") {
		t.Errorf("a home she changed: %v", err)
	}
}

// noshare's folders in private/ and groups/ are said in spaces/ too
// whenever the wiki comes to format 2, also with nothing to move; the old
// ones stay, for the history.
func TestMoveToSpacesNoshareByName(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "1", "index.md", "# Home\n")
	wk.Settings().NoshareFolder = []string{"private/", "private/alice/x/", "groups/dev/"}
	if format, err := startMove(t, wk); err != nil || format != 2 {
		t.Fatal(format, err)
	}
	for _, slug := range []string{"spaces/~/alice/plan", "spaces/dev/a", "private/alice/x/y", "groups/dev/a"} {
		if !wk.IsNoshare(slug) {
			t.Errorf("%s is shown in sharing mode", slug)
		}
	}
	got := wk.Settings().NoshareFolder
	for _, want := range []string{"private/", "spaces/", "spaces/~/alice/x/", "spaces/dev/"} {
		if !slices.Contains(got, want) {
			t.Errorf("noshare %v lacks %s", got, want)
		}
	}
}

// A wiki without .zone-format whose spaces/ holds something and whose
// private/ has folders is taken for one in the layout of spaces/, and says
// so loudly; the mark (a file the host makes) has them moved.
func TestMoveToSpacesNoFormatFileStaysUnlessAsked(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "", "private/alice/diary.md", "# D\n", "spaces/dev/office.md", "# O\n")
	lines, err := wk.SpacesMoveDryRun()
	if err != nil || !strings.Contains(strings.Join(lines, "\n"), "NOT MOVED") || !strings.Contains(strings.Join(lines, "\n"), "spaces-move-due") {
		t.Errorf("the dry run: %v %q", err, lines)
	}
	if format, err := startMove(t, wk); err != nil || format != 2 || !Exists(filepath.Join(wk.Cfg.Data, "private/alice/diary.md")) {
		t.Fatalf("the start: %d %v", format, err)
	}
	if err := os.WriteFile(wk.spacesDue(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || !Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/diary.md")) {
		t.Errorf("asked to: %v", err)
	}
}

// Links the move re-points beside a rename's: an image's link in angle
// brackets, and a reference's definition, relative to a moved file.
func TestMoveToSpacesImageAndReferenceLinks(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	shared := "![r][ref]\n\n[ref]: ../groups/dev/_assets/chart.png\n\n![a](<../groups/dev/_assets/chart.png>)\n\n<img src=\"../groups/dev/_assets/chart.png\">\n"
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "notes/links.md"), []byte(shared), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	want := "![r][ref]\n\n[ref]: ../spaces/dev/_assets/chart.png\n\n![a](<../spaces/dev/_assets/chart.png>)\n\n<img src=\"../groups/dev/_assets/chart.png\">\n"
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "notes/links.md")); got != want {
		t.Errorf("got %q", got)
	}
}

// A hook that refuses every commit: the start says that a commit by hand,
// of what it names, lets it go on; and so for the links' commit after.
func TestMoveToSpacesHookRefuses(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	beginMove(t, wk)
	hook := filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")
	_ = os.MkdirAll(filepath.Dir(hook), 0o777)
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	_, err := startMove(t, wk)
	if err == nil || !strings.Contains(err.Error(), "commit it by hand") || !strings.Contains(err.Error(), "private/alice/, spaces/~/alice/") {
		t.Fatalf("the start: %v", err)
	}
	wk.RunGit("add", "-A")
	wk.RunGit("commit", "-q", "--no-verify", "-m", "The move, by hand")
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "the links re-pointed to them can't be committed") ||
		!strings.Contains(err.Error(), "commit by hand") {
		t.Fatalf("the start after: %v", err)
	}
	wk.RunGit("add", "-A")
	wk.RunGit("commit", "-q", "--no-verify", "-m", "The links, by hand")
	if _, err := startMove(t, wk); err != nil || Exists(wk.spacesJournal()) {
		t.Errorf("after the commits by hand: %v", err)
	}
}

// A move due in a wiki whose last commit is an earlier move's, by its
// subject (the host put a group's folder back into groups/ right after
// the upgrade, never committed, and asked for the move): that commit is
// no commit of this move, which commits the folder and its links.
func TestMoveToSpacesCountsNoCommitFromBefore(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "", "groups/dev/again.md", "# Again\n\n[[groups/dev/roadmap]]\n")
	if err := os.WriteFile(wk.spacesDue(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("left uncommitted: %s", got)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/dev/again.md")); !strings.Contains(got, "[[spaces/dev/roadmap]]") {
		t.Errorf("the link isn't re-pointed: %s", got)
	}
}

// A repository the host made (git init) and never committed in: the move
// is its first commit after the start's own.
func TestMoveToSpacesUnbornHead(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "[group ops]\n[user bob]\npassword = "+HashPassword("bob-pw")+"\n")
	for rel, text := range map[string]string{"groups/ops/notes.md": "# Ops\n", "index.md": "[[groups/ops/notes]]\n", ".zone-format": "1\n"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		_ = os.WriteFile(p, []byte(text), 0o666)
	}
	c := exec.Command("git", "init", "-q")
	c.Dir = wk.Cfg.Data
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || Exists(wk.spacesJournal()) {
		t.Errorf("the start: %v", err)
	}
}

// The dry run with the mark, and with a journal, changes nothing.
func TestMoveToSpacesDryRunStates(t *testing.T) {
	t.Parallel()
	wk := usersCameWiki(t)
	before := wikiFiles(t, wk)
	if lines, err := wk.SpacesMoveDryRun(); err != nil || !strings.Contains(strings.Join(lines, "\n"), "into what is there already in spaces/~/alice/") {
		t.Errorf("with the mark: %v %q", err, lines)
	}
	sameFiles(t, before, wikiFiles(t, wk))
	m := beginMove(t, wk)
	_ = wk.spacesSteps(m)[0]()
	_ = wk.spacesSteps(m)[1]()
	_ = wk.spacesSteps(m)[2]()
	before = wikiFiles(t, wk)
	if lines, err := wk.SpacesMoveDryRun(); err != nil || !strings.Contains(strings.Join(lines, "\n"), "stopped half-way") {
		t.Errorf("with a journal: %v %q", err, lines)
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// The dry run names the pages and folders with a "~" where no page's name
// may hold one, in every state it reports, one the move takes by its path
// after the move too, and changes nothing.
func TestMoveToSpacesDryRunNamesStrayMarks(t *testing.T) {
	t.Parallel()
	dryRun := func(t *testing.T, wk *Wiki, want ...string) {
		t.Helper()
		before := wikiFiles(t, wk)
		lines, err := wk.SpacesMoveDryRun()
		said := strings.Join(lines, "\n")
		for _, w := range want {
			if !strings.Contains(said, w) {
				t.Errorf("the dry run doesn't say %q (%v):\n%s", w, err, said)
			}
		}
		sameFiles(t, before, wikiFiles(t, wk))
	}
	moving := func(t *testing.T) *Wiki {
		return layoutWiki(t, "1", "private/alice/plan.md", "# P\n", "private/alice/~scratch.md", "# S\n", "notes/a~b.md", "# A\n")
	}
	t.Run("something to move", func(t *testing.T) {
		dryRun(t, moving(t), "private/alice/ to spaces/~/alice/", "notes/a~b.md, private/alice/~scratch.md (spaces/~/alice/~scratch.md after the move)",
			`without the "~"`, "earlier Zonewiki")
	})
	t.Run("stopped half-way", func(t *testing.T) {
		wk := moving(t)
		m := beginMove(t, wk)
		_ = wk.spacesSteps(m)[0]()
		dryRun(t, wk, "stopped half-way", "notes/a~b.md", "spaces/~/alice/~scratch.md")
	})
	t.Run("nothing to move", func(t *testing.T) {
		dryRun(t, layoutWiki(t, "1", "notes/a~b.md", "# A\n"), "Nothing to move", "notes/a~b.md", "earlier Zonewiki")
	})
	t.Run("already moved", func(t *testing.T) {
		wk := layoutWiki(t, "2", "spaces/~/alice/~scratch.md", "# S\n", "~drafts/x.md", "# X\n")
		dryRun(t, wk, "nothing moves", "spaces/~/alice/~scratch.md, ~drafts/", `without the "~"`)
		if lines, _ := wk.SpacesMoveDryRun(); strings.Contains(strings.Join(lines, "\n"), "earlier Zonewiki") {
			t.Errorf("an earlier Zonewiki is named, which won't open format 2: %q", lines)
		}
	})
	t.Run("without users", func(t *testing.T) {
		wk, _ := configWiki(t, "")
		writeTestPage(t, wk, "private/alice/~scratch.md")
		dryRun(t, wk, "no users", "private/alice/~scratch.md", "earlier Zonewiki")
	})
}

// Sharing mode judges a past in private/ or groups/ by its folders' names
// and by the page lying now where it became, never by a file lying at the
// old path: a tag there hides nothing, and its absence shows nothing.
func TestPastNoshareReadsNothingAtTheOldPath(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "2", "private/alice/x.md", "---\ntags: [noshare]\n---\n# X\n", "private/alice/y.md", "# Y\n",
		"spaces/~/alice/y.md", "---\ntags: [noshare]\n---\n# Y\n")
	wk.Settings().NoshareTags = map[string]bool{"noshare": true}
	if wk.pastNoshare("private/alice/x") {
		t.Error("the tag of a file at the old path was read")
	}
	if !wk.pastNoshare("private/alice/y") || !wk.pastNoshare("Private/Alice/y") {
		t.Error("the page now where it became isn't asked")
	}
}

// usersCame's noshare change is overwritten by the stale settings.
func TestMoveToSpacesNoshareInEffectAfterUsersCame(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	wk, path := configWiki(t, "password = "+hash+"\nnoshare = private/\n")
	p := filepath.Join(wk.Cfg.Data, "private/alice/diary.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	_ = os.WriteFile(p, []byte("# D\n"), 0o666)
	_ = os.WriteFile(wk.formatPath(), []byte("1\n"), 0o666)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("noshare = private/\n[user alice]\npassword = "+hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	b, _ := os.ReadFile(path)
	t.Logf("file: %q", b)
	t.Logf("format: %q, in effect users=%v noshare=%v", fileText(t, wk.formatPath()), wk.Settings().Users != nil, wk.Settings().NoshareFolder)
	if !strings.Contains(strings.Join(wk.Settings().NoshareFolder, ","), "spaces/") {
		t.Errorf("in effect: noshare lacks spaces/: %v", wk.Settings().NoshareFolder)
	}
	if !wk.IsNoshare("spaces/~/alice/secret") {
		t.Errorf("spaces/~/alice/secret is shown in sharing mode")
	}
}

// a format-1 wiki where someone made a shared spaces/~/bob/ page on main.
func TestMoveToSpacesFormat1StopsForAnythingInSpaces(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "1", "private/alice/diary.md", "# Diary\n", "spaces/~/bob/note.md", "# planted by alice on main\n",
		"spaces/vienna/office.md", "# shared office\n")
	format, err := startMove(t, wk)
	t.Logf("format %d err %v", format, err)
	t.Logf("diary still in private/: %v; alice sees spaces/~/bob/note: %v; bob sees it: %v; alice sees spaces/vienna/office: %v",
		Exists(filepath.Join(wk.Cfg.Data, "private/alice/diary.md")),
		wk.CanSee(AsUser("alice"), "spaces/~/bob/note"), wk.CanSee(AsUser("bob"), "spaces/~/bob/note"),
		wk.CanSee(AsUser("alice"), "spaces/vienna/office"))
	if err == nil {
		t.Errorf("a format-1 wiki of an earlier Zonewiki started without moving private/alice")
	}
}

// no git: a start killed inside the merge drops the journal at the next start.
func TestMoveToSpacesResumesWithoutGit(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	_ = wk.spacesSteps(m)[0]()
	// killed after moving private/alice only
	if err := os.Rename(filepath.Join(wk.Cfg.Data, "private/alice"), filepath.Join(wk.Cfg.Data, "spaces/~/alice")); err != nil {
		_ = os.MkdirAll(filepath.Join(wk.Cfg.Data, "spaces", "~"), 0o777)
		if err := os.Rename(filepath.Join(wk.Cfg.Data, "private/alice"), filepath.Join(wk.Cfg.Data, "spaces/~/alice")); err != nil {
			t.Fatal(err)
		}
	}
	wk.Cfg.GitEnabled = false
	format, err := startMove(t, wk)
	t.Logf("format %d err %v journal %v bob still in private: %v", format, err, Exists(wk.spacesJournal()),
		Exists(filepath.Join(wk.Cfg.Data, "private/bob")))
	idx, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "index.md"))
	t.Logf("index.md: %q", idx)
	if Exists(filepath.Join(wk.Cfg.Data, "private/bob")) || strings.Contains(string(idx), "[[private/alice/plan]]") {
		t.Errorf("without git a resumed move is dropped half-done")
	}
}

// spacesCommitted true before the commit: untracked group folder merged into a committed place.
func TestMoveToSpacesNotCommittedBeforeItsCommit(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "1", "index.md", "# H\n\n[[groups/dev/roadmap]]\n", "groups/dev/roadmap.md", "# R\n")
	wk.RunGit("rm", "-r", "-q", "--cached", "groups/dev")
	wk.RunGit("commit", "-q", "-m", "untrack dev")
	t.Logf("tracked dev: %q", gitOut(wk, "ls-files", "groups/dev"))
	users := wk.Settings().Users
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	wk.Settings().Users = users
	writeTestPage(t, wk, "spaces/dev/new.md")
	if err := wk.GitCommit("alice", "Create spaces/dev/new", filepath.Join(wk.Cfg.Data, "spaces/dev/new.md")); err != nil {
		t.Fatal(err)
	}
	m, err := wk.planSpacesMove(wk.Settings(), 2)
	if err != nil || m.stopped() != nil || wk.writeSpaceFiles(m) != nil || m.newTexts(wk) != nil || wk.saveUncommitted(m) != nil ||
		wk.writeSpacesJournal(m) != nil {
		t.Fatalf("begin: %v %v", err, m.stopped())
	}
	t.Logf("folders %v pages %v", m.Folders, len(m.Pages))
	steps := wk.spacesSteps(m)
	_ = steps[0]()
	_ = steps[1]() // killed after the folders moved
	format, err := startMove(t, wk)
	idx, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "index.md"))
	t.Logf("format %d err %v journal %v index %q status %q", format, err, Exists(wk.spacesJournal()), idx, gitOut(wk, "status", "--porcelain"))
	if !strings.Contains(string(idx), "[[spaces/dev/roadmap") {
		t.Errorf("journal dropped with links un-pointed and the tree dirty")
	}
}

// a folder holding only a git-ignored file wedges every start.
func TestMoveToSpacesIgnoredOnlyFolder(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "1", "private/alice/a.md", "# A\n")
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, ".git/info/exclude"), []byte("/.zone/*\n.DS_Store\n"), 0o666)
	_ = os.MkdirAll(filepath.Join(wk.Cfg.Data, "private/ghost"), 0o777)
	_ = os.WriteFile(filepath.Join(wk.Cfg.Data, "private/ghost/.DS_Store"), []byte("x"), 0o666)
	for i := 0; i < 3; i++ {
		format, err := startMove(t, wk)
		t.Logf("start %d: format %d err %v", i, format, err)
	}
	if Exists(wk.spacesJournal()) {
		t.Errorf("wedged: the journal stays and every start fails")
	}
}

// When the first users come with a change of the settings, the noshare
// they bring is the one written on: one the same change set is kept, with
// its folders in spaces/ added.
func TestMoveToSpacesNoshareOfTheChangeKept(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	wk, path := configWiki(t, "password = "+hash+"\nnoshare = private/\n")
	_ = os.WriteFile(wk.formatPath(), []byte("1\n"), 0o666)
	if err := os.WriteFile(path, []byte("noshare = groups/dev/\n[user alice]\npassword = "+hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	got := strings.Join(wk.Settings().NoshareFolder, ",")
	if strings.Contains(got, "private/") || !strings.Contains(got, "groups/dev/") || !strings.Contains(got, "spaces/dev/") {
		t.Errorf("in effect: %v", wk.Settings().NoshareFolder)
	}
}

// With users, format 2 on disk is a condition: where it can't be written
// (or read), the first users that come with a change of the settings don't
// take effect (the settings from before stay, the error said as a broken
// settings file's), and a start with users stops.
func TestMoveToSpacesNeedsTheFormatWritten(t *testing.T) {
	t.Parallel()
	hash := HashPassword("pw")
	wk, path := configWiki(t, "password = "+hash+"\n")
	if err := os.MkdirAll(filepath.Join(wk.formatPath(), "x"), 0o777); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[user alice]\npassword = "+hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
	if wk.Settings().Users != nil || wk.SettingsError() == "" {
		t.Errorf("the users took effect without format 2: %q", wk.SettingsError())
	}
	withUsers(t, wk, "alice")
	if _, err := wk.MoveToSpaces(1); err == nil {
		t.Error("a start with users and no format 2 written goes on")
	}
}

// A footnote's definition ([^1]: …) is no reference's: the move leaves it.
func TestMoveToSpacesLeavesFootnotes(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	text := "a[^1]\n\n[^1]: ../groups/dev/_assets/chart.png\n"
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "notes/foot.md"), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "notes/foot.md")); got != text {
		t.Errorf("got %q", got)
	}
}

// A journal that can't be read is taken from the one before it, which the
// journal keeps when it is written again.
func TestMoveToSpacesJournalKeepsTheOneBefore(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	if err := wk.writeSpacesJournal(m); err != nil { // written again (a page kept): the one before is kept
		t.Fatal(err)
	}
	_ = wk.spacesSteps(m)[0]()
	_ = wk.spacesSteps(m)[1]()
	_ = wk.spacesSteps(m)[2]()
	if err := os.WriteFile(wk.spacesJournal(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || Exists(wk.spacesJournal()) {
		t.Errorf("with the journal broken: %v", err)
	}
}

// fix4Users: a wiki with a password, format 1, private/alice/diary, its
// settings file's path; a text with alice for it to change to.
func fix4Users(t *testing.T, noshare string) (*Wiki, string, string) {
	t.Helper()
	hash := HashPassword("pw")
	wk, path := configWiki(t, "password = "+hash+"\nnoshare = "+noshare+"\n")
	writeTestPage(t, wk, "private/alice/diary.md")
	_ = os.WriteFile(wk.formatPath(), []byte("1\n"), 0o666)
	return wk, path, "noshare = " + noshare + "\n[user alice]\npassword = " + hash + "\n"
}

// The settings a reload puts in effect when the first users come are
// always ones its checks passed: a newer edit of the file, between the
// reload's read and its write of noshare, is neither written over nor taken
// unchecked; the next look takes it through the checks.
func TestMoveToSpacesReloadTakesOnlyCheckedSettings(t *testing.T) {
	t.Parallel()
	wk, path, withAlice := fix4Users(t, "private/")
	if err := os.WriteFile(path, []byte(withAlice), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadSettings(mustParse(t, withAlice))
	// The newer edit: no users, no password (only a restart takes that).
	if err := os.WriteFile(path, []byte("noshare = private/, notes/secret/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := wk.usersCame(wk.Settings(), s, mustParse(t, withAlice)); err == nil && got != nil && !got.AuthOn() {
		t.Error("settings without a login, never checked, to be put in effect")
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "notes/secret/") {
		t.Errorf("the newer edit is written over: %q", b)
	}
}

// formatUnwritable: the wiki's folder made read-only, so .zone-format is
// read and can't be written (.zone/ stays writable); skipped for root, who
// writes anyway.
func formatUnwritable(t *testing.T, wk *Wiki) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	if err := os.Chmod(wk.Cfg.Data, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(wk.Cfg.Data, 0o755) })
}

// A reload refused because the format can't be written tells the change
// that brought the users (the form shows it), takes the file back, and
// writes no mark of a move due, as the mark is written only once the
// format is on disk.
func TestMoveToSpacesRefusedChangeIsTold(t *testing.T) {
	t.Parallel()
	wk, path := configWiki(t, "noshare = private/\n")
	writeTestPage(t, wk, "private/alice/diary.md")
	_ = os.WriteFile(wk.formatPath(), []byte("1\n"), 0o666)
	before := fileText(t, path)
	formatUnwritable(t, wk)
	err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("alice", "password", HashPassword("alice-pw"))
		f.Set("alice", "role", RoleAdmin)
		return nil
	})
	if err == nil || wk.Settings().Users != nil {
		t.Errorf("the change: %v, users in effect %v", err, wk.Settings().Users != nil)
	}
	if fileText(t, path) != before || Exists(wk.spacesDue()) {
		t.Errorf("the file isn't taken back (%v) or the mark is there (%v)", fileText(t, path) != before, Exists(wk.spacesDue()))
	}
}

// The NOT MOVED line says whose what lies in spaces/ is by the settings
// that are coming, not those still in effect.
func TestMoveToSpacesNotMovedSaysWhoseByTheComingSettings(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "", "private/alice/x.md", "# X\n", "spaces/~/alice/y.md", "# Y\n")
	coming := wk.Settings()
	wk.Current.Store(&Settings{})
	m, err := wk.planSpacesMove(coming, 0)
	if err != nil || len(m.becomes) == 0 || !strings.Contains(m.becomes[0], "(alice's") {
		t.Errorf("becomes: %v %v", m.becomes, err)
	}
}

// A start killed after the move's commit, which the host then reverted:
// the journal is stale, and the wiki is judged afresh by its format, so it
// is moved again; with users the start never ends with format < 2 on disk.
func TestMoveToSpacesAfterTheCommitWasReverted(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:9] {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if r := wk.RunGit("revert", "--no-edit", "HEAD~2..HEAD"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	format, err := startMove(t, wk)
	if err != nil || format != spacesFormat || fileText(t, wk.formatPath()) != "2\n" ||
		Exists(filepath.Join(wk.Cfg.Data, "private/alice")) || Exists(wk.spacesJournal()) {
		t.Errorf("the start: %d %v; format on disk %q; private/alice %v", format, err, fileText(t, wk.formatPath()),
			Exists(filepath.Join(wk.Cfg.Data, "private/alice")))
	}
}

// noshare's folders that can't be said in spaces/ at a start stop it, as
// at a reload.
func TestMoveToSpacesNoshareFailsAtStart(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "1", "index.md", "# H\n")
	wk.Settings().NoshareFolder = []string{"private/"}
	if err := os.MkdirAll(wk.ConfigPath()+".lock/x", 0o777); err != nil { // the settings file can't be written
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err == nil {
		t.Error("the start went on with noshare's folders not said in spaces/")
	}
}

// emptyMain: the main space's file there with nothing in it, as a write of
// it cut off by a kill (before writes were whole) left it; and no line of
// it in the log.
func emptyMain(t *testing.T, wk *Wiki) {
	t.Helper()
	_ = os.MkdirAll(wk.StatePath(spaceFilesDir), 0o700)
	_ = os.Remove(wk.StatePath(spacesLogName))
	if err := os.WriteFile(wk.StatePath(spaceFilesDir, mainSpaceFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// mainLogged: the log has a line of the main space's file.
func mainLogged(wk *Wiki) bool {
	b, _ := os.ReadFile(wk.StatePath(spacesLogName))
	return strings.Contains(string(b), `"space":"main"`)
}

// An empty main space's file at the upgrade (a start killed as it wrote
// it) is the upgrade's own, cut off: it is written again with its first
// list and its line in the log, and the start says so; with folders to
// move and without.
func TestMoveToSpacesWritesAnEmptyMainAgain(t *testing.T) {
	for _, wk := range []*Wiki{oldLayoutWiki(t), layoutWiki(t, "1", "index.md", "# H\n")} {
		emptyMain(t, wk)
		var format int
		var err error
		said := stderrOf(t, func() { format, err = startMove(t, wk) })
		if err != nil || format != spacesFormat {
			t.Fatalf("the start: %d %v", format, err)
		}
		if sp := readSpace(wk.StatePath(spaceFilesDir, mainSpaceFile), mainSpaceFile); !sameFirstList(sp, mainFirstList) {
			t.Errorf("main: %+v", sp)
		}
		if !mainLogged(wk) || !strings.Contains(said, "is empty") {
			t.Errorf("logged %v; said %q", mainLogged(wk), said)
		}
	}
}

// After the upgrade an empty main space's file is one that can't be read:
// the main space is no one's, and the log says so; nothing writes it.
func TestEmptyMainAfterTheUpgradeIsNoOnes(t *testing.T) {
	wk := layoutWiki(t, "2", "index.md", "# H\n")
	emptyMain(t, wk)
	said := stderrOf(t, func() {
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		wk.takeSpacesNow()
	})
	if sp := readSpace(wk.StatePath(spaceFilesDir, mainSpaceFile), mainSpaceFile); sp.Broken == "" || len(sp.Entries) > 0 {
		t.Errorf("main: %+v", sp)
	}
	if !strings.Contains(said, "main can't be read") || fileText(t, wk.StatePath(spaceFilesDir, mainSpaceFile)) != "" {
		t.Errorf("said %q", said)
	}
}

// An empty journal (a start killed as it wrote it, before anything moved)
// is no journal: the move starts over, and the start says so.
func TestMoveToSpacesEmptyJournalStartsOver(t *testing.T) {
	wk := oldLayoutWiki(t)
	beginMove(t, wk)
	if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var format int
	var err error
	said := stderrOf(t, func() { format, err = startMove(t, wk) })
	if err != nil || format != spacesFormat || Exists(wk.spacesJournal()) || Exists(filepath.Join(wk.Cfg.Data, "private/alice")) ||
		!Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/plan.md")) {
		t.Errorf("the start: %d %v", format, err)
	}
	if !strings.Contains(said, "is empty") {
		t.Errorf("said %q", said)
	}
}

// The journal's .before left by a kill after the journal went is removed
// at the next start.
func TestMoveToSpacesRemovesAStaleBefore(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.spacesJournal()+".before", []byte(`{"folders":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || Exists(wk.spacesJournal()+".before") {
		t.Errorf("the start: %v; .before there %v", err, Exists(wk.spacesJournal()+".before"))
	}
}

// An empty journal once the move's steps began (format 2 written, folders
// moved) isn't taken as cut off before anything moved: the start stops
// with what to mend, and the journal stays. So too where the format file
// says the old format again: git shows the folders moved.
func TestMoveToSpacesEmptyJournalAfterTheFoldersMoved(t *testing.T) {
	t.Parallel()
	for _, oldFormat := range []bool{false, true} {
		wk := oldLayoutWiki(t)
		was, _ := os.ReadFile(wk.formatPath())
		m := beginMove(t, wk)
		for _, step := range wk.spacesSteps(m)[:3] { // the format, the spaces' files, the folders
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}
		if oldFormat {
			if err := os.WriteFile(wk.formatPath(), was, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "can't be read") || !Exists(wk.spacesJournal()) {
			t.Errorf("old format %v: the start: %v; journal there %v", oldFormat, err, Exists(wk.spacesJournal()))
		}
	}
}

// At a due move (the users came, format 2 noted then) no start is the
// upgrade: a main space's file emptied by hand stays empty, no one's, and
// an emptied group's first list stops the move with what to do.
func TestMoveToSpacesDueLeavesAnEmptiedFile(t *testing.T) {
	t.Parallel()
	for _, file := range []string{mainSpaceFile, "dev"} {
		wk := oldLayoutWiki(t)
		users := wk.Settings().Users
		wk.Settings().Users = nil
		wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
		wk.Settings().Users = users
		if !Exists(wk.spacesDue()) || fileText(t, wk.formatPath()) != "2\n" {
			t.Fatal("no due move at format 2")
		}
		path := wk.StatePath(spaceFilesDir, file)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := startMove(t, wk)
		if text := fileText(t, path); text != "" {
			t.Errorf("%s written: %q", file, text)
		}
		if stops := file != mainSpaceFile; (err != nil) != stops || stops && !strings.Contains(err.Error(), spaceFileName(file)) {
			t.Errorf("%s: the start: %v", file, err)
		}
	}
}

// A due move (format 2 noted when the users came) whose first write of the
// journal was cut off, before anything moved: git and the disk show
// nothing moved, so the journal is none and the move is made.
func TestMoveToSpacesDueEmptyJournalStartsOver(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	users := wk.Settings().Users
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	wk.Settings().Users = users
	if !Exists(wk.spacesDue()) || fileText(t, wk.formatPath()) != "2\n" {
		t.Fatal("no due move at format 2")
	}
	if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || Exists(filepath.Join(wk.Cfg.Data, "private/alice")) {
		t.Errorf("the start: %v; private/alice/ there %v", err, Exists(filepath.Join(wk.Cfg.Data, "private/alice")))
	}
}

// A due move whose folders moved, its journal then found empty: git shows
// the folders gone from private/ and groups/, so the start stops with what
// to mend, and the journal stays.
func TestMoveToSpacesDueEmptyJournalAfterTheFoldersMoved(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	users := wk.Settings().Users
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	wk.Settings().Users = users
	m := beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:3] { // the format, the spaces' files, the folders
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if !Exists(wk.spacesDue()) {
		t.Fatal("no due move")
	}
	if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "can't be read") || !Exists(wk.spacesJournal()) {
		t.Errorf("the start: %v; journal there %v", err, Exists(wk.spacesJournal()))
	}
}

// A page in a user's private folder with a name git quotes (not ASCII),
// not committed: an edit of the users', which leaves an empty journal cut
// off, as its ASCII twin does.
func TestJournalCutOffWithANameGitQuotes(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"gruesse.md", "grüße.md"} {
		wk := oldLayoutWiki(t)
		if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "private/alice", name), []byte("# Hi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if !wk.journalCutOff() {
			t.Errorf("%s: not taken as cut off; git status %q", name,
				gitOut(wk, "status", "--porcelain", "--untracked-files=all", "--", "private"))
		}
	}
}

// A wiki at format 2 whose main space's file was emptied to close it, and
// whose format file then went (by hand, a restore without it): the start
// takes it for a new wiki or the upgrade, but the log has the file's
// first write, so the empty file is no write cut off and stays.
func TestFormatGoneLeavesAnEmptiedMain(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	main := wk.StatePath(spaceFilesDir, mainSpaceFile)
	if err := os.WriteFile(main, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.formatPath()); err != nil {
		t.Fatal(err)
	}
	wk.mainSpaceOfNewWiki(0)
	_, err := startMove(t, wk)
	if text := fileText(t, main); text != "" {
		t.Errorf("an emptied main written (the start: %v): %q", err, text)
	}
}

// The dry run changes nothing, git's index too, where a start's journal is
// there and empty (a first write of it cut off): what it asks git to judge
// that is asked without git's optional locks, as its other questions are.
func TestSpacesMoveDryRunWithACutOffJournalChangesNothing(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(wk.Cfg.Data, "index.md"), later, later); err != nil {
		t.Fatal(err) // a page whose file's time git's index doesn't have yet
	}
	before := wikiFiles(t, wk)
	if _, err := wk.SpacesMoveDryRun(); err != nil {
		t.Fatal(err)
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// A page whose links the move re-points on most of its lines keeps its
// whole history across the move, and so does a short one whose one line
// is re-pointed, an upload, a task file and a task's file: the move's
// first commit holds each byte for byte under its new name, which git
// pairs with the old (Deleted Pages lists none of them), and its second
// re-points the links.
func TestMoveToSpacesKeepsEachFilesHistory(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	data := wk.Cfg.Data
	long := "# Links\n\n"
	for i := range 8 {
		long += "- [[private/alice/plan]] and [[groups/dev/roadmap]], item " + strconv.Itoa(i) + "\n"
	}
	var versions []string
	for i, text := range []string{"# Links\n", "# Links\n\nfirst words\n", long, "[[private/alice/plan]]\n"} {
		rel := "private/alice/links.md"
		if i == 3 {
			rel = "private/alice/short.md"
		}
		if err := os.WriteFile(filepath.Join(data, rel), []byte(text), 0o666); err != nil || wk.GitCommit("alice", "Save "+rel, filepath.Join(data, rel)) != nil {
			t.Fatal("alice's commit")
		}
		versions = append(versions, headSHA(t, wk))
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(wk, "log", "-2", "--format=%an|%s"); got != "Zonewiki|"+spacesLinksMessage+"\nZonewiki|"+spacesMoveMessage {
		t.Errorf("the move's commits: %q", got)
	}
	if !strings.Contains(fileText(t, filepath.Join(data, "spaces/~/alice/links.md")), "[[spaces/~/alice/plan]]") {
		t.Error("the links aren't re-pointed")
	}
	for page, want := range map[string][]string{"spaces/~/alice/links.md": versions[:3], "spaces/~/alice/short.md": versions[3:]} {
		var shas []string
		for _, e := range wk.PageLog(AsUser("alice"), filepath.Join(data, page)) {
			shas = append(shas, e.Sha)
		}
		for _, sha := range want {
			if !slices.Contains(shas, sha) {
				t.Errorf("%s's history lacks %s: %q", page, sha, shas)
			}
		}
	}
	for _, p := range wk.ListDeletedPages() {
		if strings.HasPrefix(p.Slug, "private/") || strings.HasPrefix(p.Slug, "groups/") {
			t.Errorf("Deleted Pages lists %s", p.Slug)
		}
	}
	renamed := gitOut(wk, "diff-tree", "--no-commit-id", "-M", "-r", "--name-status", "HEAD~1") + "\n"
	for _, rel := range []string{"links.md", "short.md", "plan.md", "_assets/photo.png", "_tasks/tasks.json"} {
		if !strings.Contains(renamed, "R100\tprivate/alice/"+rel+"\tspaces/~/alice/"+rel+"\n") {
			t.Errorf("the move's commit doesn't rename private/alice/%s as it is:\n%s", rel, renamed)
		}
	}
	if !strings.Contains(renamed, "R100\t_tasks/files/t-alice/_assets/scan.png\tspaces/~/alice/_tasks/files/t-alice/_assets/scan.png\n") {
		t.Errorf("the move's commit doesn't rename the task's file as it is:\n%s", renamed)
	}
	if deleted := gitOut(wk, "diff-tree", "--no-commit-id", "-M", "-r", "--name-status", "--diff-filter=DM", "HEAD~1"); deleted != "M\t.zone-format" {
		t.Errorf("the move's commit deletes or changes more than the format:\n%s", deleted)
	}
}

// The tree the move commits is the one its one commit made before it was
// made in two (by its hash, for each of these wikis, as that build made
// it, but for the users' folders, in spaces/~/ since, and the links that
// name them): the second commit changes nothing of what the move does.
func TestMoveToSpacesCommitsTheTreeOfOneCommit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		wiki func(*testing.T) *Wiki
		tree string
	}{"old layout": {oldLayoutWiki, "56d79317a3089b444095f6b4e9595cb37c77e574"}, "users came": {usersCameWiki, "42c1abe1921fffed24ab0b5d8e48b43bb86a5948"},
		"lists": {listsLayoutWiki, "f0e218b2989f00f72173921dd6792a4060b142e0"}} {
		wk := c.wiki(t)
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		if got := gitOut(wk, "rev-parse", "HEAD^{tree}"); got != c.tree {
			t.Errorf("%s: the tree %s, not %s", name, got, c.tree)
		}
	}
}

// The move's second commit, the links re-pointed, is no undo's, even to a
// user who sees every file of it (the wiki's one user): undone, its links
// would lead where no page is. Changes offers no Undo for it either.
func TestMoveToSpacesLinksAreNoUndos(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "[user alice]\npassword = "+HashPassword("pw")+"\n")
	if err := os.RemoveAll(wk.StatePath(spaceFilesDir)); err != nil {
		t.Fatal(err)
	}
	wk.takeSpacesNow()
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Pages", ".zone-format", "1\n", "index.md", "# Home\n\n[[private/alice/plan]]\n",
		"private/alice/plan.md", "# Plan\n\n[[private/alice/ideas]]\n", "private/alice/ideas.md", "# Ideas\n")
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	alice := AsUser("alice")
	head := headSHA(t, wk)
	if err := wk.CheckUndo(alice, []string{head}); err == nil || !strings.Contains(err.Error(), "re-pointed the links to the folders the upgrade moved") {
		t.Errorf("an undo of the links' commit: %v", err)
	}
	entries := wk.WikiChanges(alice, ChangesOf{}, 10)
	if _, offered := wk.UndoOffers(alice, entries, wk.TasksOfChanges(alice, entries, false))[head]; offered || len(entries) == 0 || entries[0].Sha != head {
		t.Errorf("Changes offers to undo the links' commit (%d entries)", len(entries))
	}
}

// The log of a start says what that start moved: every folder when it
// moves them all; after a start killed half-way, only those it moves
// itself, and that the move a start began is finished; after one killed
// past a commit, that nothing moved. Not parallel: it reads the process's
// standard error.
func TestMoveToSpacesLogsWhatItMoved(t *testing.T) {
	for _, c := range []struct {
		name         string
		steps        int
		moved, notMe []string
	}{
		{"whole", -1, []string{"Zonewiki: moved private/alice/ to spaces/~/alice/", "Zonewiki: moved groups/dev/ to spaces/dev/", "Zonewiki: moved the files of 2 tasks"}, []string{"Zonewiki: finished"}},
		{"after one folder", 2, []string{"Zonewiki: moved private/bob/ to spaces/~/bob/", "Zonewiki: moved groups/dev/ to spaces/dev/", "Zonewiki: moved the files of 2 tasks",
			"Zonewiki: finished the move into spaces/ that a start began: it had moved private/alice/ to spaces/~/alice/"}, []string{"Zonewiki: moved private/alice/"}},
		{"after the move's commit", 5, []string{"Zonewiki: finished the move into spaces/ that a start began: it had moved private/alice/ to spaces/~/alice/, private/bob/ to spaces/~/bob/"},
			[]string{"Zonewiki: moved private/", "Zonewiki: moved groups/", "Zonewiki: moved the files"}},
		{"after the links' commit", 9, []string{"Zonewiki: finished the move into spaces/ that a start began", "nothing moved now"},
			[]string{"Zonewiki: moved private/", "Zonewiki: moved groups/", "Zonewiki: moved the files"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := oldLayoutWiki(t)
			if c.steps >= 0 {
				m := beginMove(t, wk)
				for i, step := range wk.spacesSteps(m)[:c.steps] {
					if err := step(); err != nil {
						t.Fatalf("step %d: %v", i, err)
					}
				}
				if c.steps == 2 {
					_ = os.MkdirAll(filepath.Join(wk.Cfg.Data, "spaces", "~"), 0o777)
					if err := os.Rename(filepath.Join(wk.Cfg.Data, "private/alice"), filepath.Join(wk.Cfg.Data, "spaces/~/alice")); err != nil {
						t.Fatal(err)
					}
				}
			}
			var err error
			said := stderrOf(t, func() { _, err = startMove(t, wk) })
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.moved {
				if !strings.Contains(said, want) {
					t.Errorf("the log doesn't say %q:\n%s", want, said)
				}
			}
			for _, not := range c.notMe {
				if strings.Contains(said, not) {
					t.Errorf("the log says %q:\n%s", not, said)
				}
			}
		})
	}
}

// TestAJournalMovesOnlyIntoAPlacesFolder: a journal read back moves a
// folder only to a user's folder (spaces/~/alice) or a made space's
// (spaces/dev), never below one, to the users' folders' spelling before
// spaces/~/ (spaces/~alice) or to spaces/~ itself.
func TestAJournalMovesOnlyIntoAPlacesFolder(t *testing.T) {
	t.Parallel()
	wk, file := new(Wiki), filepath.Join(t.TempDir(), "journal") // what it reads is the file alone
	for to, ok := range map[string]bool{"spaces/~/alice": true, "spaces/dev": true, "spaces/~alice": false, "spaces/~": false,
		"spaces/~/alice/x": false, "spaces/dev/x": false, "spaces/~/": false, "private/alice": false} {
		if err := os.WriteFile(file, []byte(`{"folders": [{"from": "private/alice", "to": "`+to+`"}]}`), 0o666); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.readJournalFile(file); (err == nil) != ok {
			t.Errorf("%s: %v", to, err)
		}
	}
}

// handEdited: oldLayoutWiki with more changes made outside Zonewiki and not
// committed, beside its own (alice's two files, dev's new draft), each in
// a file the move's commits take: an edit of the home, whose links the
// move re-points, a task added by hand to the main space's task file (no
// link in it), an edit of dev's home; and a file git ignores.
func handEdited(t *testing.T) *Wiki {
	t.Helper()
	wk := oldLayoutWiki(t)
	data := wk.Cfg.Data
	idx := filepath.Join(data, "index.md")
	edits := map[string]string{"index.md": fileText(t, idx) + "\nA HAND EDIT\n", "groups/dev/index.md": "# dev\n\nedited by hand\n", "scratch.tmp": "ignored"}
	for rel, text := range edits {
		if err := os.WriteFile(filepath.Join(data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	exclude := filepath.Join(data, ".git", "info", "exclude")
	if err := os.WriteFile(exclude, []byte(fileText(t, exclude)+"\n*.tmp\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(filepath.Join(data, "_tasks", "tasks.json"), []*Task{{ID: "t-shared", Title: "See [[groups/dev/roadmap]]", CreatedAt: "2026-01-02T10:00:00"},
		{ID: "t-milk", Title: "Buy milk", CreatedAt: "2026-01-03T10:00:00"}}); err != nil {
		t.Fatal(err)
	}
	return wk
}

// handSaved: the subject of the commit the move makes first of what was
// changed outside Zonewiki elsewhere than in a user's own folder, n files.
func handSaved(n int) string {
	return "Save " + strconv.Itoa(n) + " files before moving the folders into spaces/"
}

// What was changed outside Zonewiki and isn't committed, in a file the
// move's commits would take, elsewhere than in a user's folder, is
// committed before the move in a commit of its own, as Zonewiki's: so the
// move's commits hold only the move (dev's home, edited by hand, is
// renamed as it is, and keeps its history), and the hand edits are told
// apart, each reader seeing in Changes the files they see (dev's past
// only who is in dev). What the move doesn't take (a new page of the main
// space) stays uncommitted, as at any start; what .zone/ holds and what
// git ignores never enter.
func TestMoveToSpacesSavesOutsideChangesFirst(t *testing.T) {
	t.Parallel()
	wk := handEdited(t)
	exclude := filepath.Join(wk.Cfg.Data, ".git", "info", "exclude")
	if err := os.WriteFile(exclude, []byte("*.tmp\n"), 0o666); err != nil { // .zone/ listed by git status too
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "", "notes/new.md", "# New\n")
	root, before := gitOut(wk, "rev-list", "--max-parents=0", "HEAD"), headSHA(t, wk)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	log := strings.Split(gitOut(wk, "log", "--format=%an|%s", before+"..HEAD"), "\n")
	if !slices.Equal(log, []string{"Zonewiki|" + spacesLinksMessage, "Zonewiki|" + spacesMoveMessage, "Zonewiki|" + handSaved(4), "alice|Save 2 files in private/alice"}) {
		t.Fatalf("the commits: %q", log)
	}
	saved := gitOut(wk, "rev-parse", "HEAD~2")
	if got := gitOut(wk, "show", "--name-only", "--format=", saved); got != "_tasks/tasks.json\ngroups/dev/draft.md\ngroups/dev/index.md\nindex.md" {
		t.Errorf("the hand edits' commit holds:\n%s", got)
	}
	if got := gitOut(wk, "show", saved+":index.md"); !strings.Contains(got, "A HAND EDIT") || !strings.Contains(got, "[[private/alice/plan]]") {
		t.Errorf("the home as edited by hand: %s", got)
	}
	if got := gitOut(wk, "show", saved+":_tasks/tasks.json"); !strings.Contains(got, "Buy milk") {
		t.Errorf("the task added by hand: %s", got)
	}
	renamed := gitOut(wk, "diff-tree", "--no-commit-id", "-M", "-r", "--name-status", "HEAD~1") + "\n"
	for _, rel := range []string{"index.md", "draft.md"} {
		if !strings.Contains(renamed, "R100\tgroups/dev/"+rel+"\tspaces/dev/"+rel+"\n") {
			t.Errorf("the move's commit doesn't rename groups/dev/%s as it is:\n%s", rel, renamed)
		}
	}
	var shas []string
	for _, e := range wk.PageLog(AsUser("alice"), filepath.Join(wk.Cfg.Data, "spaces/dev/index.md")) {
		shas = append(shas, e.Sha)
	}
	if !slices.Contains(shas, root) || !slices.Contains(shas, saved) {
		t.Errorf("dev's home's history: %q, not from %s through %s", shas, root, saved)
	}
	for _, u := range []string{"alice", "bob"} {
		var files []string
		for _, e := range wk.WikiChanges(AsUser(u), ChangesOf{}, 20) {
			if e.Sha == saved {
				files = e.Files
			}
		}
		if !slices.Contains(files, "index.md") || slices.Contains(files, "groups/dev/index.md") != (u == "alice") { // dev's past is its space's
			t.Errorf("%s's Changes show of the hand edits' commit: %q", u, files)
		}
	}
	for line := range strings.SplitSeq(gitOut(wk, "status", "--porcelain", "--untracked-files=all"), "\n") {
		if line != "" && !strings.HasPrefix(line[3:], ".zone/") && line[3:] != "scratch.tmp" && line != "?? notes/new.md" {
			t.Errorf("not committed: %q", line)
		}
	}
	if got := gitOut(wk, "log", "--format=%h", "--", ".zone", "scratch.tmp", "notes/new.md"); got != "" {
		t.Errorf("committed from .zone/, what git ignores or what the move doesn't take: %s", got)
	}
}

// A start killed before the commit of what was changed outside Zonewiki,
// inside it (after git's add), after it (before the journal, or with the
// journal's write cut off) or after the journal goes on at the next start
// to what a start that wasn't killed makes: that commit once, then the
// move's two.
func TestMoveToSpacesSavesOutsideChangesOnce(t *testing.T) {
	t.Parallel()
	whole := handEdited(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	for _, point := range []string{"before", "git add", "after", "journal cut off", "journal"} {
		t.Run(point, func(t *testing.T) {
			wk := handEdited(t)
			m, err := wk.planSpacesMove(wk.Settings(), 1)
			if err != nil || wk.writeSpaceFiles(m) != nil || m.newTexts(wk) != nil {
				t.Fatalf("the plan: %v", err)
			}
			switch point {
			case "git add":
				if r := wk.RunGit("add", "-A", "--", "index.md", "_tasks/tasks.json", "groups/dev/index.md", "groups/dev/draft.md"); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			case "after", "journal cut off", "journal":
				if err := wk.saveUncommitted(m); err != nil {
					t.Fatal(err)
				}
			}
			switch point {
			case "journal cut off":
				if err := os.WriteFile(wk.spacesJournal(), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			case "journal":
				m.Base = wk.headCommit().sha
				if err := wk.writeSpacesJournal(m); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := startMove(t, wk); err != nil {
				t.Fatalf("the start after: %v", err)
			}
			sameAsWhole(t, wk, whole)
		})
	}
}

// The commit of what was changed outside Zonewiki is undone as any such
// change is where its files stay where they were and nothing changed them
// since (the main space's task file, its tasks' links not re-pointed); one
// of a folder the move took is no one's, and its undo answers as a change
// that isn't there. A wiki with nothing uncommitted gets no such commit.
func TestMoveToSpacesSavedChangesUndo(t *testing.T) {
	t.Parallel()
	for _, edited := range []string{"", "_tasks/tasks.json", "groups/dev/x.md"} {
		wk, _ := configWiki(t, "[user alice]\npassword = "+HashPassword("pw")+"\n")
		if err := os.RemoveAll(wk.StatePath(spaceFilesDir)); err != nil {
			t.Fatal(err)
		}
		wk.takeSpacesNow()
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		writeWikiFiles(t, wk, "Pages", ".zone-format", "1\n", "index.md", "# Home\n\n[[private/alice/plan]]\n",
			"private/alice/plan.md", "# Plan\n", "groups/dev/x.md", "# X\n")
		tasks := filepath.Join(wk.Cfg.Data, "_tasks", "tasks.json")
		water := &Task{ID: "t-water", Title: "Water the beds", CreatedAt: "2026-01-02T10:00:00"}
		if taskfiles.Write(tasks, []*Task{water}) != nil || wk.GitCommit("", "Tasks", tasks) != nil {
			t.Fatal("the tasks' commit")
		}
		switch edited {
		case "_tasks/tasks.json":
			if err := taskfiles.Write(tasks, []*Task{water, {ID: "t-milk", Title: "Buy milk", CreatedAt: "2026-01-03T10:00:00"}}); err != nil {
				t.Fatal(err)
			}
		case "groups/dev/x.md":
			writeWikiFiles(t, wk, "", edited, "# Edited by hand\n")
		}
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		subjects := gitOut(wk, "log", "--format=%s", "-4")
		if edited == "" {
			if subjects != spacesLinksMessage+"\n"+spacesMoveMessage+"\nTasks\nPages" {
				t.Errorf("with nothing uncommitted: %q", subjects)
			}
			continue
		}
		saved := gitOut(wk, "rev-parse", "HEAD~2")
		if got := gitOut(wk, "log", "-1", "--format=%an|%s", saved); got != "Zonewiki|"+CommitMessage(edited) {
			t.Errorf("%s: the commits %q", edited, subjects)
		}
		err, missing := wk.CheckUndo(AsUser("alice"), []string{saved}), wk.CheckUndo(AsUser("alice"), []string{strings.Repeat("ab", 20)})
		if edited == "_tasks/tasks.json" && err != nil {
			t.Errorf("an undo of the hand edit of the main space's tasks: %v", err)
		}
		if edited == "groups/dev/x.md" && (err == nil || err.Error() != strings.ReplaceAll(missing.Error(), strings.Repeat("ab", 20), saved)) {
			t.Errorf("an undo of the hand edit in the folder moved: %v, not as %v", err, missing)
		}
	}
}
