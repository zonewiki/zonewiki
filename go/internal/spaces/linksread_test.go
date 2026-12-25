package spaces

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// The links' file a link that leads nowhere (its disk away) is one that
// can't be read, not no links: a new link isn't written over it.
func TestALinksFileThatLeadsNowhereIsNotNoLinks(t *testing.T) {
	wk, _ := spacesConfig(t, linkStampUser("alice", "role = admin\n"))
	if err := os.Symlink(filepath.Join(t.TempDir(), "nowhere"), wk.linksPath()); err != nil {
		t.Fatal(err)
	}
	if links, err := wk.ReadLinks(); err == nil {
		t.Errorf("read as %v, want an error", links)
	}
	if link, err := wk.FindLink("a-token"); err == nil {
		t.Errorf("found %v, want an error", link)
	}
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice"); err == nil {
		t.Error("an invite is made over it")
	}
	if fi, err := os.Lstat(wk.linksPath()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v, %v", fi, err)
	}
}

// A wiki's first link made while the file is read: no links yet or that
// one, never a file that can't be read.
func TestTheFirstLinkMadeWhileTheLinksAreRead(t *testing.T) {
	wk, _ := spacesConfig(t, linkStampUser("alice", "role = admin\n"))
	made, done := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(made)
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := settingsfile.Write(wk.linksPath(), "[]\n"); err != nil {
				made <- err
				return
			}
			if err := os.Remove(wk.linksPath()); err != nil {
				made <- err
				return
			}
		}
	}()
	for range 20000 {
		if _, err := wk.ReadLinks(); err != nil {
			t.Errorf("a file just made: %v", err)
			break
		}
	}
	close(done)
	if err := <-made; err != nil {
		t.Fatal(err)
	}
}
