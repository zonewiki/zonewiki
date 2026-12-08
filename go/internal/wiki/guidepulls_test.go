package wiki

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	if git {
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, wk, place.MainSpaceFile, "members = owner:owns\n")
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// A note appended to a page gets a heading that dana chooses, and the
// links to the note point at that section from then on, the guide's link
// too. A heading with line breaks put a line "@diary.md" of its own into
// the guide's re-pointed link: a write of the guide no check saw. Every
// page an operation writes is asked together, so the append is refused
// and nothing is written.
func TestANotesAppendMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, true, map[string]string{"spaces/ops/t.md": "# T\n"})
	dana := AsUser("dana")
	note, err := wk.CreateQuicknote(dana, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.CreatePageOp(dana, "wiki-guide", "# Guide\n\nSee [["+note+"]].\n", ""); err != nil {
		t.Fatalf("dana writes the guide's link: %v", err)
	}
	guide, page := wikiFile(wk, "wiki-guide.md"), wikiFile(wk, "spaces/ops/t.md")
	_, _, _, err = wk.AppendQuicknote(dana, note, "spaces/ops/t", "x\n@diary.md\ny", "")
	if pullsDiary(wk) {
		t.Errorf("a note's append made the wiki's guide pull in the main space's diary: %q", wikiFile(wk, "wiki-guide.md"))
	}
	if err == nil || wikiFile(wk, "wiki-guide.md") != guide || wikiFile(wk, "spaces/ops/t.md") != page || !pagefiles.Exists(wk.SafePath(note)) {
		t.Errorf("the append isn't refused with nothing written: %v", err)
	}
}

// What the wiki's guide pulls in is read nearest first, so that a file
// taken away, or a line, never makes it pull in more: tried on many
// guides that pull in each other, every file and every line taken away in
// turn.
func TestTakingAFileAwayMakesTheGuidePullInLess(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, false, map[string]string{})
	root := wk.WikiRoot()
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
	t.Parallel()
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

// Every door that writes pages writes them through one (writeFiles), which
// asks what the wiki's guide pulls in after all the operation writes: dana
// (an admin outside the main space) can't make it pull in the diary by any
// of them, and a refused write writes nothing. The moves are tried with
// their checks skipped too (movePage, moveFolder): the write itself refuses.
func TestEveryPageWriteAsksWhatTheGuidePullsIn(t *testing.T) {
	t.Parallel()
	dana := AsUser("dana")
	guide := "# Guide\n\n@notes/style.md\n@notes/x.md\n@notes/f/q.md\n"
	added := guide + "@diary.md\n"
	for name, write := range map[string]func(wk *Wiki) error{
		"a new guide at the top": func(wk *Wiki) error { return wk.CreatePageOp(dana, "CLAUDE", "# C\n\n@diary.md\n", "") },
		"a new page the guide pulls in": func(wk *Wiki) error {
			return wk.CreatePageOp(dana, "notes/x", "# X\n\n@../diary.md\n", "")
		},
		"a replace": func(wk *Wiki) error {
			_, err := wk.ReplacePagesOp(dana, []PageNewText{{"wiki-guide", added}}, "Replace", "wiki-guide")
			return err
		},
		"an edit": func(wk *Wiki) error {
			_, _, _, err := wk.ChangePageOp(dana, "notes/style", "Edit", "", func(old string) (string, error) { return old + "@../diary.md\n", nil })
			return err
		},
		"the editor's save": func(wk *Wiki) error {
			return wk.WriteDraft(dana, "wiki-guide", wk.SafePath("wiki-guide"), &guide, added, true)
		},
		"the editor's draft": func(wk *Wiki) error {
			return wk.WriteDraft(dana, "wiki-guide", wk.SafePath("wiki-guide"), &guide, added, false)
		},
		"an edit set aside": func(wk *Wiki) error { return wk.SetAsideOp(dana, "wiki-guide", added, guide) },
		"a rename": func(wk *Wiki) error {
			_, _, err := wk.RenamePageOp(dana, "spaces/ops/p", "notes/x", "", "")
			return err
		},
		"a rename, its checks skipped": func(wk *Wiki) error {
			_, err := wk.movePage(dana, wk.SafePath("spaces/ops/p"), wk.SafePath("notes/x"), "spaces/ops/p", "notes/x", "Rename", nil)
			return err
		},
		"a folder's move": func(wk *Wiki) error {
			_, _, _, err := wk.MoveFolderOp(dana, "spaces/ops/f", "notes/f", "", "")
			return err
		},
		"a folder's move, its checks skipped": func(wk *Wiki) error {
			_, _, err := wk.moveFolder(dana, "spaces/ops/f", "notes/f", "Move", nil)
			return err
		},
		"a note moved into the wiki": func(wk *Wiki) error {
			text := "# Idea\n\n@../diary.md\n"
			note, err := wk.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			_, _, err = wk.MoveQuicknote(dana, note, "notes", "x", false, "", "")
			return err
		},
		"a note appended to a page the guide pulls in": func(wk *Wiki) error {
			text := "@../diary.md\n"
			note, err := wk.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				return nil
			}
			_, _, _, err = wk.AppendQuicknote(dana, note, "notes/style", "Idea", "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := pullsWiki(t, true, map[string]string{
				"wiki-guide.md": guide, "notes/style.md": "# Style\n",
				"spaces/ops/p.md": "# P\n\n@../diary.md\n", "spaces/ops/f/q.md": "# Q\n\n@../../diary.md\n",
			})
			before := map[string]string{}
			for _, rel := range []string{"wiki-guide.md", "notes/style.md", "notes/x.md", "notes/f/q.md", "CLAUDE.md", "spaces/ops/p.md", "spaces/ops/f/q.md"} {
				before[rel] = wikiFile(wk, rel)
			}
			err := write(wk)
			if pullsDiary(wk) {
				t.Fatalf("the guide pulls in the diary: %v", err)
			}
			if err == nil {
				t.Error("not refused")
			}
			for rel, text := range before {
				if now := wikiFile(wk, rel); now != text {
					t.Errorf("%s written: %q, was %q", rel, now, text)
				}
			}
		})
	}
}

// A space's guide pulls in p one step away (spaces/dev/AGENTS.md: @p.md)
// and p pulls in q, two steps away: both are the guide's, written only by
// the space's owners. Another guide of the space (spaces/dev/A/AGENTS.md)
// reaches p three steps deep, where its lines aren't read. Read nearest
// first, p is read where it is one step away, and q is the guide's
// whichever guide is read first: bob, who writes in the space but doesn't
// own it, writes neither.
func TestASpacesGuidesPullsAreReadNearestFirst(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, wk, "dev", "members = alice:owns, bob:writes\n")
	for rel, text := range map[string]string{
		"spaces/dev/AGENTS.md":   "# Guide\n\n@p.md\n",
		"spaces/dev/p.md":        "# P\n\n@q.md\n",
		"spaces/dev/q.md":        "# Q\n",
		"spaces/dev/A/AGENTS.md": "# Guide of A\n\n@x.md\n",
		"spaces/dev/A/x.md":      "# X\n\n@y.md\n",
		"spaces/dev/A/y.md":      "# Y\n\n@../p.md\n",
	} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	bob := AsUser("bob")
	for _, slug := range []string{"spaces/dev/p", "spaces/dev/q", "spaces/dev/A/x", "spaces/dev/A/y"} {
		if !wk.GuideRefused(bob, slug) {
			t.Errorf("bob writes %s, which the space's guide pulls in", slug)
		}
	}
	if wk.GuideRefused(bob, "spaces/dev/z") {
		t.Error("a page no guide pulls in is a guide's")
	}
}

// What a space's guides pull in is read nearest first too, so that a file
// taken away, or a line, never makes them pull in more: tried on many
// guides of a space that pull in each other, every file and every line
// taken away in turn.
func TestTakingAFileAwayMakesASpacesGuidePullInLess(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, entriesUser("alice", ""))
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, wk, "dev", "members = alice:owns\n")
	root := wk.WikiRoot()
	names := []string{"AGENTS.md", "A/AGENTS.md", "A/B/CLAUDE.md", "a.md", "b.md", "A/c.md", "A/d.md", "A/B/e.md", "f.md"}
	rnd := rand.New(rand.NewPCG(3, 4))
	file := func(name string) string {
		return filepath.Join(root, "spaces", "dev", filepath.FromSlash(name))
	}
	subset := func(what string, got, of map[string]bool) {
		for f := range got {
			if !of[f] {
				t.Fatalf("%s: the space's guides pull in %s, which they didn't before (%v, before %v)", what, f, got, of)
			}
		}
	}
	for range 60 { // each try writes the files on disk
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
		// The files on disk with skip not there and the line cut of the
		// file of that name taken away (none for 0): what the guides pull
		// in then.
		pulls := func(skip, of string, cut int) map[string]bool {
			for _, name := range names {
				lines, ok := texts[name]
				if !ok || name == skip {
					_ = os.Remove(file(name))
					continue
				}
				if name == of {
					lines = slices.Delete(slices.Clone(lines), cut, cut+1)
				}
				_ = os.MkdirAll(filepath.Dir(file(name)), 0o777)
				if err := os.WriteFile(file(name), []byte(strings.Join(lines, "\n")+"\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			return wk.readGuideImports()
		}
		all := pulls("", "", 0)
		for _, name := range names {
			subset(name+" taken away", pulls(name, "", 0), all)
			for i := 1; i < len(texts[name]); i++ {
				subset(name+"'s line "+texts[name][i]+" taken away", pulls("", name, i), all)
			}
		}
	}
}

// Set aside after a conflict on the wiki's guide: dana's text (mine) is
// committed, then the guide is put back as it is (theirs). The guide pulls
// in the diary by the owner's line, which dana's text doesn't hold.
// Putting the guide back as it was adds nothing: both writes are asked as
// one, against the guide as it was before, so neither is refused and the
// guide isn't left with dana's text.
func TestSettingAsideAnEditOfTheGuidePutsItBack(t *testing.T) {
	t.Parallel()
	theirs := "# Guide\n\n@diary.md\n\nThe owner's words.\n"
	wk := pullsWiki(t, true, map[string]string{"wiki-guide.md": theirs})
	dana := AsUser("dana")
	if err := wk.SetAsideOp(dana, "wiki-guide", "# Guide\n\nDana's words.\n", theirs); err != nil {
		t.Errorf("set aside refused: %v", err)
	}
	if got := wikiFile(wk, "wiki-guide.md"); got != theirs {
		t.Errorf("the guide after Set aside: %q, want it back as it was", got)
	}
	if log := wk.RunGit("log", "--format=%s").Stdout; !strings.HasPrefix(log, "Reload wiki-guide\nSet aside an edit of wiki-guide\n") {
		t.Errorf("history: %q", log)
	}
}

// A refused operation commits nothing: not the text a page held
// uncommitted (keepPending), nor another user's draft (CommitOthersDrafts),
// which an operation commits first only once it may be made. The owner
// keeps a draft of a page; dana's appends to a page that isn't there and
// under a heading the page has, her Keep mine of the guide with a line
// that pulls in the diary, and her moves the guide's check refuses
// (tried with the moves' own checks skipped, so the write's check
// refuses), leave the history as it was.
func TestARefusedOperationCommitsNothing(t *testing.T) {
	t.Parallel()
	dana := AsUser("dana")
	for name, write := range map[string]func(wk *Wiki, note string) error{
		"an append to no page": func(wk *Wiki, note string) error {
			_, _, _, err := wk.AppendQuicknote(dana, note, "spaces/ops/none", "Idea", "")
			return err
		},
		"an append under a heading the page has": func(wk *Wiki, note string) error {
			_, _, _, err := wk.AppendQuicknote(dana, note, "spaces/ops/p", "Idea", "")
			return err
		},
		"Keep mine after a conflict": func(wk *Wiki, _ string) error {
			cur := wikiFile(wk, "wiki-guide.md")
			return wk.KeepMineOp(dana, "wiki-guide", wk.SafePath("wiki-guide"), &cur, cur+"@diary.md\n")
		},
		"a rename": func(wk *Wiki, _ string) error {
			_, _, err := wk.RenamePageOp(dana, "spaces/ops/q", "notes/x", "", "")
			return err
		},
		"a rename, its checks skipped": func(wk *Wiki, _ string) error {
			_, err := wk.movePage(dana, wk.SafePath("spaces/ops/q"), wk.SafePath("notes/x"), "spaces/ops/q", "notes/x", "Rename", nil)
			return err
		},
		"a folder's move, its checks skipped": func(wk *Wiki, _ string) error {
			_, _, err := wk.moveFolder(dana, "spaces/ops/f", "notes/f", "Move", nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := pullsWiki(t, true, map[string]string{
				"wiki-guide.md": "# Guide\n\n@notes/x.md\n@notes/f/r.md\n", "notes/a.md": "# A\n",
				"spaces/ops/p.md": "# P\n\n## Idea\n", "spaces/ops/q.md": "# Q\n\n@../diary.md\n",
				"spaces/ops/f/r.md": "# R\n\n@../../diary.md\n",
			})
			text := "An idea.\n"
			note, err := wk.CreateQuicknote(dana, "idea", &text, "")
			if err != nil {
				t.Fatal(err)
			}
			cur := "# A\n"
			if err := wk.WriteDraft(AsUser("owner"), "notes/a", wk.SafePath("notes/a"), &cur, "# A\n\nThe owner's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(wk.SafePath("spaces/ops/q"), []byte("# Q\n\n@../diary.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(wk.SafePath("spaces/ops/f/r"), []byte("# R\n\n@../../diary.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(wk.SafePath("wiki-guide"), []byte("# Guide\n\n@notes/x.md\n@notes/f/r.md\n\nNot in git yet.\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			head := headSHA(t, wk)
			if err := write(wk, note); err == nil {
				t.Fatal("not refused")
			}
			if now := headSHA(t, wk); now != head {
				t.Errorf("committed: %s", wk.RunGit("log", "--format=%s", head+".."+now).Stdout)
			}
		})
	}
}

// A page named wiki-guide in another case at the top is the wiki's guide,
// as PlaceOf takes it (where file names don't tell case apart it is the
// one file): what it pulls in is read and asked as wiki-guide's is.
func TestTheWikisGuideInAnotherCasePullsIn(t *testing.T) {
	t.Parallel()
	wk := pullsWiki(t, false, map[string]string{"Wiki-Guide.md": "# Guide\n\n@notes/style.md\n", "notes/style.md": "# Style\n"})
	if !wk.PlaceOf("Wiki-Guide").WikiGuide() || !wk.readGuidePulls(nil)["notes/style"] {
		t.Errorf("Wiki-Guide's pull isn't read: %v", wk.readGuidePulls(nil))
	}
	text := "# Guide\n\n@notes/style.md\n@diary.md\n"
	if err := wk.GuidePullRefused(AsUser("dana"), wk.SafePath("Wiki-Guide"), text); err == nil {
		t.Error("dana makes Wiki-Guide pull in the diary")
	}
}
