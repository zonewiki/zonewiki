package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), an admin, with dana an admin outside it, who owns the space
// ops (her group's), and the files given (by their paths from the wiki). dana writes the
// wiki's guide (main/wiki-guide), as every admin does, but must never make
// it pull in a page of the main space, main/diary.md among them.
func pullsWiki(t *testing.T, files map[string]string) *Content {
	t.Helper()
	cn, _ := configContent(t, storetest.EntriesUser("owner", "role = admin\n")+storetest.EntriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, cn, "ops", "members = dana:owns\n")
	files["main/diary.md"] = "# Diary\n\nsecret\n"
	rels := make([]string, 0, len(files))
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	storetest.GitOn(t, cn.Store, "ops") // ops a store, and a history in both, which a change of two spaces needs
	storeMirror(t, cn, rels...)         // and in the store, where it isn't git
	return cn
}

// pullsDiary: the wiki's guide pulls in the diary now, read anew, or dana
// (outside the main space) reads it.
func pullsDiary(cn *Content) bool {
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	return cn.ReadGuidePulls(nil)["main/diary"] || cn.CanSee(access.AsUser("dana"), "main/diary") || cn.PlaceOf("main/diary").WikiGuide()
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(cn *Content, rel string) string {
	if storetest.KeptWhole() && strings.HasSuffix(rel, ".md") {
		text, _, _ := cn.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
		return text
	}
	b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// A tag's rename writes the pages whose embeds and task links name it: one
// of them the wiki's guide, with a line that leads into spaces/ through a
// task link's text ("@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md",
// from main/ as the guide is).
// The rename spells the link anew (a / in its value escaped), which would
// leave one folder fewer before the line's ".."s and pull in the diary. A
// line with a "?" or "[" pulls nothing, and the rename adds no pull. dana,
// outside the main space, writes the line; owner, an admin in it, renames
// the tag: a rename writes only what its user sees, the guide by an admin.
func TestATagsRenameMakesTheGuidePullNothingNew(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, map[string]string{"main/q.md": "# Q\n\n[[tasks: tag=old]]\n"})
	dana := access.AsUser("dana")
	line := "@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md"
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.CreatePageOp(ph, dana, "main/wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	if !cn.PlaceOf("main/wiki-guide").WikiGuide() {
		t.Fatal("main/wiki-guide isn't the wiki's guide: the test would pull nothing whatever the rename does")
	}
	if pullsDiary(cn) {
		t.Fatal("the line pulls in the diary as written")
	}
	if _, err := cn.RenameTagOp(ph, access.AsUser("owner"), "old", "new", false, ""); err != nil {
		t.Fatalf("the rename: %v", err)
	}
	if got := wikiFile(cn, "main/wiki-guide.md"); !strings.Contains(got, "tag=new") {
		t.Fatalf("the rename left the guide's line as it was, so it says nothing of the pull: %q", got)
	}
	if pullsDiary(cn) {
		t.Errorf("a tag's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "main/wiki-guide.md"))
	}
}
