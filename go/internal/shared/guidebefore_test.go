package shared

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A page written through LandFiles while a page that pulls it into the
// wiki's guide can't be read: bob, outside the main space, adds a line for
// a main page he doesn't see, and nothing is written, else he would read
// it as the guide's once the page between can be read again.
func TestLandFilesRefusesALineAnUnreadGuideWouldPullIn(t *testing.T) {
	storetest.OnDiskOnly(t, "a pulled page that can't be read (a link to itself) only a disk has")
	const style = "# Style\n"
	sh := testShared(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n@notes/between.md\n", "main/notes/between": "# Between\n\n@style.md\n",
		"main/notes/style": style, "main/notes/secret": "# Secret\n",
	})
	accesstest.Groups(t, sh.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, sh.Access, place.MainSpaceFile, "members = alice:owns\n")
	between := filepath.Join(sh.Cfg.Data, "main", "notes", "between.md")
	if err := os.Remove(between); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("between.md", between); err != nil {
		t.Fatal(err)
	}
	file, text := filepath.Join(sh.WikiRoot(), "main", "notes", "style.md"), style+"\n@secret.md\n"
	pi, err := sh.PageStore().Stat(context.Background(), "main/notes/style")
	if err != nil {
		t.Fatal(err)
	}
	land := func(user string) (written []string, err error) {
		sh.WithPagesLocked(func(ph PagesHeld) {
			written, _, err = sh.LandFiles(ph, access.AsUser(user), []FileLand{{Path: file, Text: &text, At: pi.At}},
				FileWrites{}, store.Landing{User: user, Message: "Update style"})
		})
		return written, err
	}
	if written, err := land("bob"); err == nil || len(written) > 0 {
		t.Errorf("bob's line for a page he doesn't see: written %v, %v", written, err)
	}
	if got, _ := os.ReadFile(file); string(got) != style {
		t.Errorf("the page after the refusal: %q", got)
	}
	if written, err := land("alice"); err != nil || len(written) != 1 {
		t.Errorf("alice, who writes the main space: written %v, %v", written, err)
	}
}
