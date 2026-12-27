package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// lineBreaks: the line breaks a heading or a name may hold, each of which
// a reader of the page's lines (mdtext.SplitLines) ends a line at.
var lineBreaks = []string{"\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " "}

// A tag's new name is written into every page whose embeds name the tag:
// one with a line break is refused, with nothing written (the tag's
// clean-up makes a hyphen of most, but leaves U+001C-U+001E, which end a
// line).
func TestATagsNewNameWithALineBreakIsRefused(t *testing.T) {
	t.Parallel()
	cn := opsWiki(t, map[string]string{layouttest.Space("ops", "p.md"): "# P\n\n[[tasks: tag=old]]\n"})
	ph := sharedtest.HoldPages(t, cn)
	for _, br := range lineBreaks {
		_, err := cn.RenameTagOp(ph, access.AsUser("dana"), "old", "new"+br+"@other.md", false, "")
		if _, ok := refusal.RefusalOf(err); !ok {
			t.Errorf("%q: the rename isn't refused: %v", br, err)
		}
		if got, _ := accesstest.DataFile(t, cn.Access, layouttest.Space("ops", "p.md")); got != "# P\n\n[[tasks: tag=old]]\n" {
			t.Fatalf("%q: the rename wrote %q", br, got)
		}
	}
}

// opsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), an admin, with dana an admin outside it, who owns the space
// ops, and the files given (by their paths from the wiki).
func opsWiki(t *testing.T, files map[string]string) *Content {
	t.Helper()
	cn, _ := configContent(t, storetest.EntriesUser("owner", "role = admin\n")+storetest.EntriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = owner:owns\n")
	accesstest.WriteSpace(t, cn.Access, "ops", "members = dana:owns\n")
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
	storetest.GitOn(t, cn.Store, "ops")      // ops a store, and a history in both, which a change of two spaces needs
	accesstest.Mirror(t, cn.Access, rels...) // and in the store, where it isn't git
	return cn
}
