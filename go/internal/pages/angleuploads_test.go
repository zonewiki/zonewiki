package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// A link in angle brackets names its file whole, spaces and all, in every
// form an upload's address has (its _assets/ and /uploads/…, with the
// wiki's own address before it or not), never the file its first word
// names; another site's, and a path below no upload, is none.
func TestAnAngleBracketsUploadLinkIsReadWhole(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"[d](</_assets/My Deck.pdf>)":                                     {"|My Deck.pdf|"},
		"[d](</spaces/dev/_assets/My Deck.pdf>)":                          {"spaces/dev|My Deck.pdf|"},
		"[d](</uploads/dev/My Deck.pdf>)":                                 {"spaces/dev|My Deck.pdf|"},
		"[d](</uploads/main/My Deck.pdf>)":                                {"|My Deck.pdf|"},
		"[d]: </uploads/~alice/journal/My Deck.pdf> \"T\"":                {"spaces/~alice/journal|My Deck.pdf|"},
		"[d](<https://wiki.example.org/uploads/dev/My (1) Deck.pdf#p=2>)": {"spaces/dev|My (1) Deck.pdf|#p=2"},
		"[d](<https://other.example.org/uploads/dev/My Deck.pdf>)":        nil,
		"[d](</uploads/dev/sub dir/My Deck.pdf>)":                         nil,
		"[d](</_assets/sub dir/My Deck.pdf>)":                             nil,
		"[a](</uploads/dev/a b.pdf>) [c](/uploads/dev/c.pdf)":             {"spaces/dev|a b.pdf|", "spaces/dev|c.pdf|"},
	} {
		var got []string
		for _, r := range UploadRefs(text, "wiki.example.org", nil) {
			got = append(got, r.Folder+"|"+r.File+"|"+r.Keep)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// A page moved to another space takes along the file its link in angle
// brackets names, under each address, and links the copy; the file the
// name's first word names stays, and nothing of it is copied.
func TestAMovedPagesAngleBracketsUploadLinkTakesItsFile(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]string{
		"/spaces/dev/_assets/My Deck.pdf": "[d](</spaces/ops/_assets/My%20Deck.pdf>)\n",
		"/uploads/dev/My Deck.pdf":        "[d](</uploads/ops/My%20Deck.pdf>)\n",
	} {
		cn := movesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		for _, n := range []string{"My", "My Deck.pdf"} {
			movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), n), []byte(n))
		}
		from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
		movesPutFile(t, cn, from+".md", []byte("[d](<"+address+">)\n"))
		movesHistoryOn(t, cn)
		alice := access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
			t.Errorf("%s: %v", address, err)
			continue
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, to+".md")); got != want {
			t.Errorf("%s: moved: %q, want %q", address, got, want)
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My Deck.pdf"))); got != "My Deck.pdf" {
			t.Errorf("%s: the copy holds %q", address, got)
		}
		if storeHas(cn, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My"))) {
			t.Errorf("%s: the file its first word names was copied", address)
		}
	}
}
