//go:build unix

package access

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// A made space's line in .zone/spaces.log is written while its file is
// still locked, so two changes of one space log in the order they wrote:
// spaces.log is a full pipe here, whose writer waits for it to be read,
// and the lock is tried once the file is written.
func TestAMadeSpacesLogLineIsWrittenUnderItsFilesLock(t *testing.T) {
	ac := spacesWiki(t)
	log := ac.StatePath(people.SpacesLogName)
	_ = os.Remove(log)
	if err := syscall.Mkfifo(log, 0o600); err != nil {
		t.Fatal(err)
	}
	pipe, err := syscall.Open(log, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipe)
	for { // filled, whatever a pipe holds here
		if _, err := syscall.Write(pipe, make([]byte, 512)); err != nil {
			break
		}
	}
	done := make(chan error)
	go func() {
		done <- ac.EditSpaceFile("alice", "dev", func(f *settingsfile.File, _ people.Space, _ *people.SpaceLogLine) error {
			f.Set("", "title", "Dev two")
			return nil
		})
	}()
	for b, _ := os.ReadFile(ac.StatePath(people.SpaceFilesDir, "dev")); !strings.Contains(string(b), "Dev two"); b, _ = os.ReadFile(ac.StatePath(people.SpaceFilesDir, "dev")) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	lock, err := os.OpenFile(filepath.Join(ac.StatePath(people.SpaceFilesDir), ".dev.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Error("the file's lock was let go before its log line")
	}
	for {
		_, _ = syscall.Read(pipe, make([]byte, 1<<16))
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		case <-time.After(time.Millisecond):
		}
	}
}

// A line of .zone/spaces.log waits for whoever is writing another (a change
// of another space, a command): it looks at how the log ends only once
// that one is done, and so is never glued to a line cut off meanwhile.
func TestASpacesLogLineWaitsForAnother(t *testing.T) {
	ac := spacesWiki(t)
	log := ac.StatePath(people.SpacesLogName)
	unlock, err := store.LockFile(log)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ac.RecordSpaceChange(people.SpaceLogLine{By: "alice", Space: "dev"})
	}()
	select {
	case <-done:
		t.Error("the line was written beside another's")
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(log, []byte(`{"at":"20`), 0o600); err != nil { // the other's, cut off
		t.Fatal(err)
	}
	unlock()
	<-done
	if got := plaintest.FileText(t, log); !strings.HasPrefix(got, `{"at":"20`+"\n{") || !strings.HasSuffix(got, "}\n") {
		t.Errorf("the log: %q, want the line on its own", got)
	}
}
