package news

import (
	"errors"
	"os"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
)

// A page watched, or no longer, or its news marked read, with a watch file that can't be read isn't
// said done, and the file is left as it is.
func TestAWatchThatCantBeKeptIsAnError(t *testing.T) {
	wk, alice := testNews(t, map[string]string{"main/a": "# A\n"}), access.AsUser("alice")
	if err := wk.SetWatch(alice, "main/a", true); err != nil {
		t.Fatal(err)
	}
	path := wk.WatchPath("alice")
	if err := errors.Join(os.Remove(path), os.Symlink(path, path)); err != nil {
		t.Fatal(err)
	}
	wk.WatchStore.By = nil // as at a start
	for _, on := range []bool{false, true} {
		if err := wk.SetWatch(alice, "main/a", on); !pagefiles.NothingChanged(err) {
			t.Errorf("on %v: %v", on, err)
		}
	}
	// Nor is a mark on Updates, though no news and no mention is known now.
	for what, err := range map[string]error{
		"mentions read": wk.MarkMentionsRead("alice", "main/a"), "mentions unread": wk.UnreadMentions("alice", "main/a"),
		"watched read": wk.ReadWatched(&shared.Req{User: alice}), "watched unread": wk.UnreadWatched(&shared.Req{User: alice}, "main/a"),
	} {
		if !pagefiles.NothingChanged(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := os.Readlink(path); err != nil {
		t.Errorf("written over: %v", err)
	}
}

// Mark read sent several times at once (a double click): Mark unread still
// gives the news back, as the first alone keeps what was seen before.
func TestAWatchedPageMarkedTwiceAtOnceIsGivenBack(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"main/a": "# A\n"})
	newsWithUsers(t, wk, "alice", "carol")
	rq := &shared.Req{User: access.AsUser("alice")}
	if err := wk.SetWatch(rq.User, "main/a", true); err != nil {
		t.Fatal(err)
	}
	newsCommitText(t, wk, "carol", "main/a.md", "# A\n\ntwo\n", "Update main/a")
	lost := 0
	for range 200 {
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = wk.ReadWatched(&shared.Req{User: access.AsUser("alice")}, "main/a")
			}()
		}
		wg.Wait()
		_ = wk.UnreadWatched(rq, "main/a")
		if len(wk.WatchNews(rq)) == 0 {
			lost++
			wk.ChangeWatches("alice", func(w *shared.Watched) bool { delete(w.Seen, "main/a"); w.Read = nil; return true })
		}
	}
	if lost > 0 {
		t.Errorf("unread gave nothing back %d of 200 times", lost)
	}
}
