package wiki

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed; a move whose files can't go along refused before anything is
// written, through every door.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/refusal"
)

// spacesPutFile writes data at rel in the wiki, its folders made.
func spacesPutFile(t *testing.T, wk *spacesTestWiki, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
}

// copiesSaid: a plan's copies, each as the space it goes to names it and
// whether it was there already.
func copiesSaid(plan content.UploadPlan) []string {
	var out []string
	for _, c := range plan.Copies {
		out = append(out, fmt.Sprintf("%s:%v", c.Rel, c.There))
	}
	return out
}

// A space ended into another whose uploads' folder is in the way is
// refused before the end's question, as a move is.
func TestAnEndWhoseFilesCantGoIsRefusedBeforeItsQuestion(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesPutFile(t, wk, "spaces/garden/_assets/a.png", []byte("a"))
	spacesPutFile(t, wk, "spaces/garden/beds.md", []byte("# Beds\n\n![a](/spaces/garden/_assets/a.png)\n"))
	spacesPutFile(t, wk, "spaces/shed/_assets", []byte("not a folder"))
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	_, err := wk.EndSpaceOp(access.AsUser("alice"), "garden", SpacePagesMove, "shed", "beds", "", false)
	var ask *AskError
	if errors.As(err, &ask) {
		t.Errorf("asked first, refused only after the yes: %s", ask.Text())
	}
	if pe, ok := refusal.RefusalOf(err); !ok || !strings.Contains(pe.Error(), "spaces/shed/_assets is in the way") {
		t.Errorf("refused with %v", err)
	}
}
