package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Content {
	t.Helper()
	cn, _ := configContent(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	if git {
		cn.Cfg.Caps.History = true
		if err := cn.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, cn, "ops", "members = dana:owns\n")
	files["diary.md"] = "# Diary\n\nsecret\n"
	rels := make([]string, 0, len(files))
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	storeMirror(t, cn, rels...) // and in the store, where it isn't git
	if git {
		if r := cn.RunGit("add", "-A"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := cn.RunGit("commit", "-q", "-m", "The wiki's files"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return cn
}

// pullsDiary: the wiki's guide pulls in the diary now, read anew, or dana
// (outside the main space) reads it.
func pullsDiary(cn *Content) bool {
	cn.GuidePulls.Lock()
	cn.GuidePulls.Slugs = nil
	cn.GuidePulls.Unlock()
	return cn.ReadGuidePulls(nil)["diary"] || cn.CanSee(access.AsUser("dana"), "diary") || cn.PlaceOf("diary").WikiGuide()
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(cn *Content, rel string) string {
	if store.OpenerInUse() != nil && strings.HasSuffix(rel, ".md") {
		text, _, _ := cn.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
		return text
	}
	b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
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
	cn := pullsWiki(t, false, map[string]string{layouttest.Space("ops", "p.md"): "# P\n\n[[tasks: tag=old]]\n"})
	dana := access.AsUser("dana")
	line := "@spaces/[/tasks?tag=old,a/..&z=/../../../diary.md"
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.CreatePageOp(ph, dana, "wiki-guide", "# Guide\n\n"+line+"\n", ""); err != nil {
		t.Fatalf("dana writes the guide's line: %v", err)
	}
	if pullsDiary(cn) {
		t.Fatal("the line pulls in the diary as written")
	}
	_, _ = cn.RenameTagOp(ph, dana, "old", "new", false, "")
	if pullsDiary(cn) {
		t.Errorf("a tag's rename made the wiki's guide pull in the main space's diary: %q", wikiFile(cn, "wiki-guide.md"))
	}
}
