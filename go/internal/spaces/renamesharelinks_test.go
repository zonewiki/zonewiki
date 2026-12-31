package spaces

import (
	"os"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/settingsfile"
)

// A group renamed while another change takes the spaces' lists up, just as
// the settings are written and before they are in effect: its people are in
// its spaces all the while, so the share links they made stay; and the old
// name is out of the lists as the renaming returns.
func TestARenameBesideAnotherChangeKeepsTheShareLinks(t *testing.T) {
	t.Parallel()
	for what, take := range map[string]func(wk *spacesTestWiki) (rest func()){
		"a space's change":    func(wk *spacesTestWiki) func() { return wk.TakeSpaces() },
		"a deletion for good": func(wk *spacesTestWiki) func() { return wk.SwapGoingNow() },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			wk := twinsWiki(t)
			_, _, err := wk.MakeShare(access.AsUser("ben"), "barn/x", false, 7)
			mustDo(t, err)
			was, err := os.ReadFile(wk.ConfigPath())
			mustDo(t, err)
			wk.ReloadMu.Lock() // the renaming writes, then waits here for its look
			done := make(chan error, 1)
			go func() { done <- twinsRename(wk) }()
			written := false
			for end := time.Now().Add(time.Minute); !written && time.Now().Before(end); time.Sleep(time.Millisecond) {
				now, _ := os.ReadFile(wk.ConfigPath())
				written = string(now) != string(was)
			}
			h, err := wk.LockSettings() // let go by the renaming: all it does under it is done
			mustDo(t, err)
			rest := take(wk)
			h.Unlock()
			in := wk.CanWrite(access.AsUser("ben"), "barn/x")
			wk.ReloadMu.Unlock()
			rest()
			mustDo(t, <-done)
			if !written || !in {
				t.Errorf("the settings written: %v; ben writes barn meanwhile: %v", written, in)
			}
			if links, err := wk.Shares(); err != nil || len(links) != 1 {
				t.Errorf("ben's links left: %+v, %v", links, err)
			}
			twinsLists(t, wk, "renamed", "root:owns, @build:writes", "@build:owns")
			if sp, _ := wk.SpaceOnHost("barn"); SpaceEntriesText(sp.Entries) != "root:owns, @build:writes" {
				t.Errorf("in effect as the renaming returns: %s", SpaceEntriesText(sp.Entries))
			}
			twinsPeople(t, wk, "renamed")
		})
	}
}

// A group made anew by the old name before a renaming took it out of the
// lists keeps the entries its owner has given it since, also where only the
// file has it yet (qa) or only the settings in effect still do (ops); one
// that names no one is taken out.
func TestARenameLeavesTheEntriesOfAGroupMadeSince(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	mustDo(t, twinsRename(wk))
	mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { f.Set("rob", "groups", "dev, ops"); return nil }))
	followHand(t, wk, func(f *settingsfile.File) {
		f.Set("rob", "groups", "dev, qa")
		f.SetGroup("qa", "id", "9f2c41d07ab35e68")
	})
	spacesWriteSpace(t, wk, "shed", "members = @build:owns, @dev:reads, @ops:reads, @qa:reads, @gone:reads\n")
	wk.oldNamesOut(&settingsStep{by: "ann", twins: map[string]string{"@dev": "@build", "@ops": "@build", "@qa": "@build", "@gone": "@build"}})
	twinsLists(t, wk, "made since", "root:owns, @build:writes", "@build:owns, @dev:reads, @ops:reads, @qa:reads")
}

// A renaming the host's older text was saved over: the group is there again
// by its old name, the same by its id, and its people keep their spaces.
func TestARenameSavedOverKeepsThePeople(t *testing.T) {
	t.Parallel()
	wk := twinsWiki(t)
	followHand(t, wk, func(f *settingsfile.File) { f.SetGroup("dev", "id", "9f2c41d07ab35e68") })
	followLook(wk)
	err := groupsHoldOver(t, wk, func(old, _ string) string { return old + "# a note\n" }, func() error { return twinsRename(wk) })
	if err == nil || !wk.Settings().MemberOf("ben", "dev") {
		t.Fatalf("said %v; ben in dev: %v", err, wk.Settings().MemberOf("ben", "dev"))
	}
	twinsPeople(t, wk, "saved over")
}
