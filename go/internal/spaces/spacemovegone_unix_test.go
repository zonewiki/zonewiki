//go:build unix

package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store"
)

// A task written just as a space's move ends, its intent removed while
// the write reads it, is made: the record gone is no damaged one. The
// move is stopped at its last stage and its intent.json made a pipe,
// whose reader waits until the intent is gone, no sleeps
// (TestSpaceMoveBesideAStoreMade met it now and then).
func TestSpaceMoveEndsWhileATaskIsWritten(t *testing.T) {
	wk := spaceMoveWiki(t)
	stop := errors.New("stopped by the test")
	spacesSet(t, &spaceMoving, func(at string) error {
		if at == store.SpaceStageOwn {
			return stop
		}
		return nil
	})
	if err := spaceMoveMakePrivate(t, wk); !errors.Is(err, stop) {
		t.Fatalf("the move: %v", err)
	}
	open, err := wk.OpenSpaceIntents()
	if err != nil || len(open) != 1 {
		t.Fatalf("after the stop: %+v, %v", open, err)
	}
	dir := wk.StatePath("sequences", open[0].ID)
	path := filepath.Join(dir, "intent.json")
	text, err := os.ReadFile(path)
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("no pipe: %v", err)
	}
	removed := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0) // waits for the reader
		if err != nil {
			removed <- err
			return
		}
		_, err = f.Write(text)
		if err = errors.Join(err, os.RemoveAll(dir)); err != nil {
			_ = os.Remove(path) // no later reader waits on it for good
		}
		removed <- errors.Join(err, f.Close())
	}()
	data := jsonobj.Obj{}
	data.Set("title", "oil")
	if _, err := wk.Tasks.CreateTask(access.AsUser("bob"), data, commitwords.TaskCreated.Say()); err != nil {
		t.Errorf("the task beside the move's end: %v", err)
	}
	if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil { // never read: the writer let go
		defer f.Close()
		t.Error("the write never read the intent")
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
}
