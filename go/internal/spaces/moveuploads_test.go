package spaces

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed; a move whose files can't go along refused before anything is
// written, through every door.

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// spacesPutFile writes data at rel in the wiki, its folders made.
func spacesPutFile(t *testing.T, wk *spacesTestWiki, rel string, data []byte) {
	t.Helper()
	spacesByHand(t, wk, rel, string(data))
}

// A space ended into another whose uploads' folder is in the way is
// refused before the end's question, as a move is.
func TestAnEndWhoseFilesCantGoIsRefusedBeforeItsQuestion(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesPutFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), []byte("a"))
	spacesPutFile(t, wk, layouttest.Space("garden", "beds.md"), []byte("# Beds\n\n![a](/spaces/garden/_assets/a.png)\n"))
	spacesPutFile(t, wk, layouttest.Uploads(layouttest.Space("shed")), []byte("not a folder"))
	ph := sharedtest.HoldPages(t, wk)
	_, err := wk.EndSpaceOp(ph, access.AsUser("alice"), "garden", SpacePagesMove, "shed", "beds", "", false)
	var ask *shared.AskError
	if errors.As(err, &ask) {
		t.Errorf("asked first, refused only after the yes: %s", ask.Text())
	}
	if pe, ok := refusal.RefusalOf(err); !ok || !strings.Contains(pe.Error(), "spaces/shed/_assets is in the way") {
		t.Errorf("refused with %v", err)
	}
}
