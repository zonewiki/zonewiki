package content

import (
	"os"
	"testing"
	"time"
)

// A watch file that couldn't be read, repaired on disk, is shown without
// a write by or for its user: read again at a read, at most once a minute.
func TestAWatchFileRepairedIsShownWithoutAWrite(t *testing.T) {
	t.Parallel()
	cn, clock := watchFileContent(t)
	path := brokenWatchFile(t, cn, "alice")
	if w := cn.WatchesOf("alice"); !w.Empty() {
		t.Fatalf("broken: %+v", w)
	}
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := cn.WatchesOf("alice"); !w.Empty() {
		t.Errorf("read again within the minute: %+v", w)
	}
	*clock = clock.Add(2 * time.Minute)
	if w := cn.WatchesOf("alice"); w.Watch["notes"] != 1 {
		t.Errorf("after the repair and a minute: %+v", w)
	}
}
