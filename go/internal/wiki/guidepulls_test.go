package wiki

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the made space ops,
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\n"))
	if git {
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, wk, mainSpaceFile, "members = owner:owns\n")
	writeSpace(t, wk, "ops", "members = dana:owns\n")
	files["diary.md"] = "# Diary\n\nsecret\n"
	for rel, text := range files {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if git {
		if r := wk.RunGit("add", "-A"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := wk.RunGit("commit", "-q", "-m", "The wiki's files"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return wk
}

// pullsDiary: the wiki's guide pulls in the diary now, read anew, or dana
// (outside the main space) reads it.
func pullsDiary(wk *Wiki) bool {
	wk.guidePulls.Lock()
	wk.guidePulls.slugs = nil
	wk.guidePulls.Unlock()
	return wk.readGuidePulls(nil)["diary"] || wk.CanSee(AsUser("dana"), "diary") || wk.PlaceOf("diary").WikiGuide()
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(wk *Wiki, rel string) string {
	b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// A tag's rename writes the pages whose embeds and task links name it: one
// of them the wiki's guide, with a line that leads into spaces/ through a
// task link's text ("@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md").
// The rename spells the link anew (a / in its value escaped), which would
// leave one folder fewer before the line's ".."s and pull in the diary. A
// line with a "?" or "[" pulls nothing, and the rename adds no pull.
func TestATagsRenameMakesTheGuidePullNothingNew(t *testing.T) {
	wk := pullsWiki(t, false, map[string]string{"spaces/ops/p.md": "# P\n\n[[tasks: tag=old]]\n"})
	dana := AsUser("dana")
	line := "@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md"
	if err := wk.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	if pullsDiary(wk) {
		t.Fatal("the line pulls in the diary as written")
	}
	_, _ = wk.RenameTagOp(dana, "old", "new", false, "")
	if pullsDiary(wk) {
		t.Errorf("a tag's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(wk, "wiki-guide.md"))
	}
}

// A page's rename re-points the links to it, the guide's too: one in a
// line "@[x](spaces/ops/a.md)/../../../../diary.md" leads out of the wiki
// and pulls in nothing; renamed one folder deeper it would reach the
// diary. Such a line pulls nothing at all, and the rename adds no pull.
func TestAPagesRenameMakesTheGuidePullNothingNew(t *testing.T) {
	wk := pullsWiki(t, true, map[string]string{"spaces/ops/a.md": "# A\n"})
	dana := AsUser("dana")
	line := "@[x](spaces/ops/a.md)/../../../../diary.md"
	if err := wk.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _ = wk.RenamePageOp(dana, "spaces/ops/a", "spaces/ops/b/c", "", "yes")
	if pullsDiary(wk) {
		t.Errorf("a page's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(wk, "wiki-guide.md"))
	}
}

// The same through a folder's move: the link's page moves with its folder
// one folder deeper.
func TestAFoldersMoveMakesTheGuidePullNothingNew(t *testing.T) {
	wk := pullsWiki(t, true, map[string]string{"spaces/ops/x/a.md": "# A\n"})
	dana := AsUser("dana")
	line := "@[x](spaces/ops/x/a.md)/../../../../../diary.md"
	if err := wk.CreatePageOp(dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	_, _, _, _ = wk.MoveFolderOp(dana, "spaces/ops/x", "spaces/ops/y/z", "", "yes")
	if pullsDiary(wk) {
		t.Errorf("a folder's move made the wiki's guide pull in the main space's diary: %q", wikiFile(wk, "wiki-guide.md"))
	}
}

// The guides at the top pull in each other (AGENTS.md pulls in CLAUDE.md,
// which pulls in wiki-guide, which pulls in notes/style): every one of
// them is read from the top, so notes/style is one step away and its lines
// are read, whatever pulls it in deeper. dana's line "@../diary.md" in it
// is refused as she writes it, and a delete of a guide (AGENTS.md here)
// can only make the guide pull in less.
func TestADeleteMakesTheGuidePullNothingNew(t *testing.T) {
	wk := pullsWiki(t, true, map[string]string{"wiki-guide.md": "# Guide\n\n@notes/style.md\n", "notes/style.md": "# Style\n"})
	dana := AsUser("dana")
	for _, step := range []struct{ slug, text string }{{"AGENTS", "# A\n\n@CLAUDE.md\n"}, {"CLAUDE", "# C\n\n@wiki-guide.md\n"}} {
		if err := wk.CreatePageOp(dana, step.slug, step.text, ""); err != nil {
			t.Fatalf("%s: %v", step.slug, err)
		}
	}
	_, _, _, err := wk.ChangePageOp(dana, "notes/style", "Edit", "", func(old string) (string, error) { return old + "\n@../diary.md\n", nil })
	if pullsDiary(wk) {
		t.Fatal("dana's line in notes/style pulls in the diary")
	}
	if err == nil {
		t.Error("dana's line in notes/style, read from the top, isn't refused")
	}
	// The line written by hand, which a guide holds then as it may: the
	// delete leaves the guide pulling in what it did, or less.
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "notes", "style.md"), []byte("# Style\n\n@../diary.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	before := wk.readGuidePulls(nil)
	if _, err := wk.DeletePageOp(dana, "AGENTS", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for slug := range wk.readGuidePulls(nil) {
		if !before[slug] {
			t.Errorf("the delete made the guide pull in %s", slug)
		}
	}
}

// What the wiki's guide pulls in is read nearest first, so that a file
// taken away, or a line, never makes it pull in more: tried on many
// guides that pull in each other, every file and every line taken away in
// turn.
func TestTakingAFileAwayMakesTheGuidePullInLess(t *testing.T) {
	wk := pullsWiki(t, false, map[string]string{})
	root := wk.wikiRoot()
	names := []string{"wiki-guide.md", "AGENTS.md", "CLAUDE.md", "a.md", "b.md", "notes/c.md", "notes/d.md", "notes/deep/e.md", "f.md"}
	rnd := rand.New(rand.NewPCG(1, 2))
	subset := func(what string, got, of map[string]bool) {
		for slug := range got {
			if !of[slug] {
				t.Fatalf("%s: the guide pulls in %s, which it didn't before (%v, before %v)", what, slug, got, of)
			}
		}
	}
	for range 300 {
		texts := map[string][]string{}
		for _, name := range names {
			if rnd.IntN(5) == 0 {
				continue // not there
			}
			lines := []string{"# " + name}
			for range rnd.IntN(4) {
				to := names[rnd.IntN(len(names))]
				rel, _ := filepath.Rel(filepath.Dir(name), to)
				lines = append(lines, "@"+filepath.ToSlash(rel))
			}
			texts[name] = lines
		}
		over := func(skip string) map[string]*string {
			o := map[string]*string{}
			for _, name := range names {
				var text *string
				if lines, ok := texts[name]; ok && name != skip {
					s := strings.Join(lines, "\n") + "\n"
					text = &s
				}
				o[filepath.Join(root, filepath.FromSlash(name))] = text
			}
			return o
		}
		all := wk.readGuidePulls(over(""))
		for _, name := range names {
			subset(name+" taken away", wk.readGuidePulls(over(name)), all)
			for i := 1; i < len(texts[name]); i++ {
				o := over("")
				kept := slices.Delete(slices.Clone(texts[name]), i, i+1)
				s := strings.Join(kept, "\n") + "\n"
				o[filepath.Join(root, filepath.FromSlash(name))] = &s
				subset(name+"'s line "+texts[name][i]+" taken away", wk.readGuidePulls(o), all)
			}
		}
	}
}

// A line pulls in a file it names plainly: not one whose path holds a ?, #,
// [, ( or %, nor one that leaves the wiki's folder on the way, even when it
// comes back.
func TestAGuidesLinePullsInWhatItNamesPlainly(t *testing.T) {
	root := t.TempDir()
	guide := filepath.Join(root, "notes", "AGENTS.md")
	for spec, want := range map[string]string{
		"style.md":                 "notes/style.md",
		"../diary.md":              "diary.md",
		"a/../style.md":            "notes/style.md",
		"./x/./y.md":               "notes/x/y.md",
		"../../wiki/diary.md":      "",
		"a/../../../x/diary.md":    "",
		"[x](a.md)/../../diary.md": "",
		"a?b=1/../diary.md":        "",
		"a#b.md":                   "",
		"a%2F../diary.md":          "",
		"(a)/../diary.md":          "",
	} {
		got, ok := PullTarget(root, guide, spec)
		rel, _ := filepath.Rel(root, got)
		if want == "" && ok || want != "" && (!ok || filepath.ToSlash(rel) != want) {
			t.Errorf("@%s pulls in %q (%v), want %q", spec, rel, ok, want)
		}
	}
}
