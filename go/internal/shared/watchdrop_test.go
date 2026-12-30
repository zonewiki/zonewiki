package shared

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// watchDropWatched: a watch file with something of each kind under every
// space of keys (a list and an ask of the made ones).
func watchDropWatched(at int64, keys ...string) *Watched {
	w := &Watched{Watch: map[string]int64{}, Seen: map[string]SeenAt{}, Mentions: map[string]PageMention{}, Lists: map[string]string{}, Asks: map[string]SpaceAsk{},
		Read: &MarkReadUndo{At: at, Mentions: map[string]PageMention{}, Seen: map[string]SeenAt{}}, Mail: []string{"tasks"}}
	for _, key := range keys {
		w.Pins = append(w.Pins, key)
		w.Watch[key+"/"], w.Watch[key+"/plan"], w.Seen[key+"/plan"] = 1, 2, SeenAt{At: 3}
		w.Mentions[key+"/plan"] = PageMention{At: 4, By: "bob"}
		w.Read.Mentions[key+"/old"], w.Read.Seen[key+"/plan"] = PageMention{At: 4, By: "bob"}, SeenAt{At: 1}
		if !strings.Contains(key, "/") {
			w.Lists["@"+key+"#team"], w.Asks[key+"/frank"] = "2026-11-15T09:30", SpaceAsk{At: at}
		}
	}
	return w
}

// watchDropText: user's watch file as it is written.
func watchDropText(t *testing.T, sh *Shared, user string) string {
	t.Helper()
	b, err := os.ReadFile(sh.WatchPath(user))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// Every user's file loses what is of the space, whoever they are, and keeps
// the neighbours' and their own settings; who had pinned it alone has then
// chosen no pin, which the file says.
func TestDropSpaceWatchesTakesTheKeysAlone(t *testing.T) {
	keys := []string{"dev", "dev2", "dev-x", "Dev", "~/alice/dev", "~/alicia/dev"}
	for _, key := range []string{"dev", "~/alice/dev"} {
		sh := testShared(t, nil)
		at := sh.Now().Unix()
		var others []string
		for _, k := range keys {
			if k != key {
				others = append(others, k)
			}
		}
		for _, user := range []string{"alice", "gone"} {
			sh.ChangeWatches(user, func(w *Watched) bool { *w = *watchDropWatched(at, keys...); return true })
		}
		sh.ChangeWatches("only", func(w *Watched) bool { *w = Watched{Watch: map[string]int64{key + "/": 1}}; return true })
		sh.ChangeWatches("pinned", func(w *Watched) bool { w.Pins = []string{key}; return true })
		sh.ChangeWatches("want", func(w *Watched) bool { *w = *watchDropWatched(at, others...); return true })
		want := watchDropText(t, sh, "want")
		for range 2 {
			if err := sh.DropSpaceWatches(storage.StoreKey(key)); err != nil {
				t.Fatal(err)
			}
			for _, user := range []string{"alice", "gone", "want"} {
				if got := watchDropText(t, sh, user); got != want {
					t.Errorf("%s: %s's file is\n%s\nwant\n%s", key, user, got, want)
				}
			}
			if got := watchDropText(t, sh, "only"); got != "" {
				t.Errorf("a file with nothing left: %s", got)
			}
			if w, err := ReadWatched(sh.WatchPath("pinned")); err != nil || w.Pins == nil || len(w.Pins) > 0 {
				t.Errorf("the only pin gone: %#v, %v, want none, chosen", w.Pins, err)
			}
		}
	}
}

// A file that can't be read is an error, stays as it is, and stops no other
// user's; a second run after it is mended takes it.
func TestDropSpaceWatchesSaysAFileItCantRead(t *testing.T) {
	sh := testShared(t, nil)
	sh.ChangeWatches("alice", func(w *Watched) bool { w.Watch["dev/plan"] = 1; return true })
	bad := sh.WatchPath("bob")
	if err := os.WriteFile(bad, []byte(`{"watch":{"dev/markedpage"`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := sh.DropSpaceWatches("dev")
	if err == nil || !strings.Contains(err.Error(), "bob") || strings.Contains(err.Error(), "markedpage") {
		t.Errorf("%v", err)
	}
	if got := watchDropText(t, sh, "bob"); got != `{"watch":{"dev/markedpage"` {
		t.Errorf("written over: %q", got)
	}
	if got := watchDropText(t, sh, "alice"); got != "" {
		t.Errorf("alice's stayed: %s", got)
	}
	if err := os.WriteFile(bad, []byte(`{"watch":{"dev/markedpage":1,"main/x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sh.DropSpaceWatches("dev"); err != nil || strings.Contains(watchDropText(t, sh, "bob"), "dev/") || !strings.Contains(watchDropText(t, sh, "bob"), "main/x") {
		t.Errorf("mended: %v, %s", err, watchDropText(t, sh, "bob"))
	}
}

// A change that couldn't be written is an error again the next time, not
// "nothing there": the file still has the space.
func TestDropSpaceWatchesTriesAFailedWriteAgain(t *testing.T) {
	sh := testShared(t, nil)
	sh.ChangeWatches("alice", func(w *Watched) bool { w.Watch["dev/plan"], w.Watch["main/x"] = 1, 1; return true })
	path, before := sh.WatchPath("alice"), watchDropText(t, sh, "alice")
	// A folder in the file's place, which no file is renamed over.
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := sh.DropSpaceWatches("dev"); err == nil {
			t.Fatalf("run %d: a file that can't be written is no error", i)
		}
	}
	if err := errors.Join(os.Remove(path), os.WriteFile(path, []byte(before), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := sh.DropSpaceWatches("dev"); err != nil || strings.Contains(watchDropText(t, sh, "alice"), "dev") {
		t.Errorf("%v", err)
	}
}

// A user who changes their watches at the same moment loses nothing.
func TestDropSpaceWatchesBesideAWriter(t *testing.T) {
	sh := testShared(t, nil)
	sh.ChangeWatches("alice", func(w *Watched) bool { w.Watch["dev/plan"] = 1; return true })
	done := make(chan bool)
	go func() {
		for i := range 40 {
			sh.ChangeWatches("alice", func(w *Watched) bool { w.Watch["main/p"+string(rune('A'+i))] = 1; return true })
			time.Sleep(time.Millisecond / 10)
		}
		close(done)
	}()
	for range 10 {
		if err := sh.DropSpaceWatches("dev"); err != nil {
			t.Error(err)
		}
	}
	<-done
	w, err := ReadWatched(sh.WatchPath("alice"))
	if err != nil || len(w.Watch) != 40 {
		t.Errorf("%d watches: %v", len(w.Watch), err)
	}
}

// A user's file goes whatever it holds, on the disk and in memory; a link
// in its place goes, not what it leads to; none there is fine, and what
// can't be deleted is an error and stays in effect.
func TestDropWatchFileTakesOneUsersAlone(t *testing.T) {
	sh := testShared(t, nil)
	on := func(w *Watched) bool { *w = *watchDropWatched(sh.Now().Unix(), "main"); return true }
	sh.ChangeWatches("alice", on)
	sh.ChangeWatches("alicia", on)
	for range 2 {
		if err := sh.DropWatchFile("alice"); err != nil {
			t.Fatal(err)
		}
		if got := watchDropText(t, sh, "alice"); got != "" || len(sh.WatchesOf("alice").Watch) > 0 {
			t.Errorf("alice's stayed: %q, %v", got, sh.WatchesOf("alice"))
		}
	}
	if watchDropText(t, sh, "alicia") == "" || len(sh.WatchesOf("alicia").Watch) == 0 {
		t.Error("alicia's went too")
	}
	if err := os.WriteFile(sh.WatchPath("alice"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if sh.ChangeWatches("alice", on) {
		t.Fatal("a damaged file was changed")
	}
	if err := sh.DropWatchFile("alice"); err != nil || !sh.ChangeWatches("alice", on) {
		t.Errorf("a damaged file: %v", err)
	}
	if err := errors.Join(sh.DropWatchFile("alice"), os.Symlink(sh.WatchPath("alicia"), sh.WatchPath("alice")), sh.DropWatchFile("alice")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(sh.WatchPath("alice")); err == nil || watchDropText(t, sh, "alicia") == "" {
		t.Errorf("a link: %v, %q", err, watchDropText(t, sh, "alicia"))
	}
	if err := os.MkdirAll(sh.WatchPath("alice")+"/in", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "", "../watch/alicia", ".x"} {
		if err := sh.DropWatchFile(user); err == nil {
			t.Errorf("%q: no error", user)
		}
	}
}
