package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
)

// oldLayoutWiki: a wiki with git and users as an earlier Zonewiki kept it,
// in format 1: alice (in dev) and bob, their pages in private/<user>/, the
// group dev's in groups/dev/ and those of ops (a group nobody is in) in
// groups/ops/, a removed user's folder private/ghost/; pages, uploads, a
// note, a guide, private and group tasks whose text links the old paths,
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
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", "")+"[group ops]\nowners = bob\n")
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
		"groups/Bad_Name/x.md":                   "# X\n",
		".zone-format":                           "1\n",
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
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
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
// keeps by a page's path, in one commit by Zonewiki with the format in it
// (alice's uncommitted text committed first, in her name); what can be no
// place stays, and a second start does nothing.
func TestMoveToSpaces(t *testing.T) {
	wk := oldLayoutWiki(t)
	before := gitOut(wk, "rev-parse", "HEAD")
	format, err := startMove(t, wk)
	if err != nil || format != spacesFormat {
		t.Fatalf("the move: %d, %v", format, err)
	}
	data := wk.Cfg.Data
	for _, rel := range []string{"spaces/~alice/index.md", "spaces/~alice/plan.md", "spaces/~alice/_assets/photo.png",
		"spaces/~alice/2026-01-02_10-00-00_x.md", "spaces/~alice/new.md", "spaces/~alice/_tasks/tasks.json", "spaces/~bob/diary.md",
		"spaces/~ghost/old.md", "spaces/dev/roadmap.md", "spaces/dev/_assets/chart.png", "spaces/dev/AGENTS.md", "spaces/dev/draft.md",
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
	if got := fileText(t, filepath.Join(data, "spaces/~alice/ideas.md")); got != "# Ideas\n\nmore\n" {
		t.Errorf("alice's uncommitted text: %q", got)
	}
	texts := map[string][]string{
		"index.md": {"[[spaces/~alice/plan|", "[[spaces/dev/roadmap|", "[r](spaces/dev/roadmap.md)", "![chart](/spaces/dev/_assets/chart.png)",
			"```\n[[groups/dev/roadmap]] /groups/dev/_assets/chart.png\n```"},
		"notes/shared.md":        {"(/page/spaces/~bob/diary)"},
		"spaces/~alice/plan.md":  {"[[spaces/~alice/ideas]]", "[[spaces/dev/roadmap]]", "[diary](../~bob/diary.md)", "(/spaces/~alice/_assets/photo.png)"},
		"spaces/~alice/index.md": {"[[spaces/~alice/plan]]"},
		"spaces/~bob/diary.md":   {"[[spaces/~alice/plan|"},
		"spaces/dev/roadmap.md":  {"(/spaces/dev/_assets/chart.png)"},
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
	if a := tasks["t-alice"]; a == nil || a.Title != "Read [[spaces/~alice/plan]]" ||
		!strings.Contains(a.Description, "(/spaces/~alice/_assets/photo.png)") || !strings.Contains(a.Description, "[[spaces/dev/roadmap") {
		t.Errorf("alice's task: %+v", a)
	}
	if d := tasks["t-dev"]; d == nil || d.Title != "Review [[spaces/dev/roadmap]]" {
		t.Errorf("dev's task: %+v", d)
	}
	// One commit by Zonewiki, after alice's own, with the format in it.
	log := strings.Split(gitOut(wk, "log", "--format=%an|%s", before+"..HEAD"), "\n")
	if !slices.Equal(log, []string{"Zonewiki|Move the users' and the groups' folders into spaces/", "alice|Save 2 files in private/alice"}) {
		t.Errorf("the commits: %q", log)
	}
	changed := gitOut(wk, "show", "--name-only", "--format=", "HEAD")
	for _, want := range []string{".zone-format", "spaces/~alice/plan.md", "private/alice/plan.md", "spaces/dev/draft.md", "index.md", "_tasks/tasks.json"} {
		if !strings.Contains(changed, want) {
			t.Errorf("the commit doesn't hold %s: %s", want, changed)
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
	for _, key := range []string{"spaces/~alice/plan", "spaces/dev/", "index"} {
		if _, ok := w.Watch[key]; !ok {
			t.Errorf("alice doesn't watch %s: %v", key, w.Watch)
		}
	}
	if _, ok := w.Seen["spaces/~alice/plan"]; !ok {
		t.Errorf("what alice saw: %v", w.Seen)
	}
	if _, ok := w.Mentions["spaces/dev/roadmap"]; !ok {
		t.Errorf("alice's mentions: %v", w.Mentions)
	}
	if !Exists(wk.StatePath("drafts", "alice", "spaces", "~alice", "plan.json")) || Exists(wk.StatePath("drafts", "alice", "private")) {
		t.Error("the text left in a conflict didn't follow its page")
	}
	if Exists(wk.StatePath("index", "groups")) || Exists(wk.spacesJournal()) {
		t.Error("the old index or the journal is still there")
	}
	// Who sees what.
	sees := map[string][]string{"spaces/~alice/plan": {"alice"}, "spaces/~bob/diary": {"bob"}, "spaces/dev/roadmap": {"alice"},
		"spaces/~ghost/old": nil, "spaces/ops/notes": nil, "private/notes": nil, "notes/shared": {"alice", "bob"}}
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
	for _, c := range []struct {
		name, make, want string
	}{
		{"a spaces of its own", "spaces/x.md", "the wiki has a folder spaces of its own"},
		{"a place in spaces taken", "spaces/~alice/x.md", "spaces/~alice/ is there already, and so is private/alice/"},
		{"a page named spaces", "spaces.md", "the page spaces.md would be seen by no one"},
		{"a page named private", "Private.md", "the page Private.md would be seen by no one"},
		{"private in another case", "Private/carol/x.md", "Private is private in another case: rename it to private"},
		{"a user's folder in another case", "private/Carol/x.md", "private/Carol/ is spelled in another case than Zonewiki spells a folder's name: rename it to private/carol/"},
		{"a folder of a name spaces keeps", "groups/admins/x.md", "groups/admins/ would be the folder of a group named admins"},
		{"a group of a name spaces keeps", "", "the group main has a name spaces/ keeps for itself"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := oldLayoutWiki(t)
			if c.make != "" {
				writeTestPage(t, wk, c.make)
			} else {
				wk.Settings().Users["bob"].Groups = []string{"main"}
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
	wk := oldLayoutWiki(t)
	before := wikiFiles(t, wk)
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(lines, "\n")
	for _, want := range []string{"private/alice/ to spaces/~alice/ (alice's)", "private/ghost/ to spaces/~ghost/ (no user's",
		"groups/dev/ to spaces/dev/ (the group dev's", "groups/ops/ to spaces/ops/", "in alice's name, the 2 files",
		"index.md", "spaces/~alice/plan.md", "private/notes.txt", "groups/Bad_Name", "format 2"} {
		if !strings.Contains(said, want) {
			t.Errorf("the dry run doesn't say %q:\n%s", want, said)
		}
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// A start stopped half-way (some folders moved, a page written) goes on
// from there at the next start, to what a start that wasn't stopped makes;
// and a move whose commit fails leaves the wiki as it was told: the folders
// moved, the format as before, and the next start commits it.
func TestMoveToSpacesResumes(t *testing.T) {
	whole := oldLayoutWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	wk := oldLayoutWiki(t)
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil || wk.saveFormerDrafts(m) != nil || m.newTexts(wk) != nil || wk.writeSpacesJournal(m) != nil {
		t.Fatal(err)
	}
	first := m.Folders[0]
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "spaces"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(wk.Cfg.Data, first.From), filepath.Join(wk.Cfg.Data, first.To)); err != nil {
		t.Fatal(err)
	}
	if err := WriteText(filepath.Join(wk.Cfg.Data, "index.md"), m.Pages["index.md"]); err != nil {
		t.Fatal(err)
	}
	// The commit fails once (git's lock is taken), then works.
	lock := filepath.Join(wk.Cfg.Data, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "can't be committed") {
		t.Fatalf("with git's lock taken: %v", err)
	}
	if fileText(t, wk.formatPath()) != "1\n" || !Exists(wk.spacesJournal()) || Exists(filepath.Join(wk.Cfg.Data, "private", "bob")) {
		t.Errorf("after the failed commit: format %q, journal %v", fileText(t, wk.formatPath()), Exists(wk.spacesJournal()))
	}
	os.Remove(lock)
	if format, err := startMove(t, wk); err != nil || format != spacesFormat {
		t.Fatalf("the start after: %d, %v", format, err)
	}
	got, want := wikiFiles(t, wk), wikiFiles(t, whole)
	delete(got, "HEAD")
	delete(want, "HEAD")
	for _, m := range []map[string]string{got, want} {
		for k := range m {
			if k == ".zone/config" || strings.HasPrefix(k, ".zone/usage") { // its hashes; counts by the day
				delete(m, k)
			}
		}
	}
	sameFiles(t, want, got)
	if a, b := gitOut(wk, "log", "--format=%an|%s"), gitOut(whole, "log", "--format=%an|%s"); a != b {
		t.Errorf("the history:\n%s\nnot as\n%s", a, b)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
}

// Without users nothing moves, and a new wiki is noted as the first
// format; a wiki that gets its first users with nothing to move is noted
// as spacesFormat at once, one with something to move is moved at its next
// start; a new wiki with users goes straight to spacesFormat.
func TestMoveToSpacesFormats(t *testing.T) {
	wk := oldLayoutWiki(t)
	users := wk.Settings().Users
	wk.Settings().Users = nil
	before := wikiFiles(t, wk)
	if format, err := startMove(t, wk); format != 1 || err != nil {
		t.Errorf("without users: %d, %v", format, err)
	}
	sameFiles(t, before, wikiFiles(t, wk))
	wk.usersCame(wk.Settings(), &Settings{Users: users})
	sameFiles(t, before, wikiFiles(t, wk)) // the next start moves them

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
	fresh.usersCame(fresh.Settings(), &Settings{Users: map[string]*User{"alice": {Name: "alice"}}})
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
	newPages := []string{"spaces/~alice/plan.md", "# Plan\n", "spaces/dev/roadmap.md", "# Roadmap\n", "spaces/~ghost/x.md", "# X\n"}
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
				if k != "HEAD" && k != ".zone-format" && after[k] != v {
					t.Errorf("%s changed", k)
				}
			}
			if got := fileText(t, wk.formatPath()); got != "2\n" {
				t.Errorf(".zone-format says %q", got)
			}
			if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
				t.Errorf("not committed: %q", got)
			}
			if !wk.CanSee(AsUser("alice"), "spaces/~alice/plan") || wk.CanSee(AsUser("bob"), "spaces/dev/roadmap") ||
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
	wk.usersCame(&Settings{}, &Settings{Users: users})
	if got := fileText(t, wk.formatPath()); got != "2\n" {
		t.Errorf("by the settings: %q", got)
	}
}

// A wiki without .zone-format whose users' folders are in private/ and
// nothing in spaces/ is one an earlier Zonewiki served before it wrote the
// format file: its folders move.
func TestMoveToSpacesTakesAWikiFromBeforeTheFormatFile(t *testing.T) {
	wk := layoutWiki(t, "", "private/alice/plan.md", "# Plan\n", "groups/dev/roadmap.md", "# Roadmap\n", "index.md", "[[private/alice/plan]]\n")
	if format, err := startMove(t, wk); err != nil || format != spacesFormat {
		t.Fatalf("the start: %d, %v", format, err)
	}
	if !Exists(filepath.Join(wk.Cfg.Data, "spaces", "~alice", "plan.md")) || !Exists(filepath.Join(wk.Cfg.Data, "spaces", "dev", "roadmap.md")) {
		t.Error("not moved")
	}
}
