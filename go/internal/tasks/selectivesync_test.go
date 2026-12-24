package tasks

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// With ZONE_SYNC on, a task that makes its file new (a private one, the
// first in alice's own list, made before) syncs each folder once: the write's Land
// syncs the file's folder, the write itself doesn't as well.
func TestATaskFolderIsSyncedOnceWithZoneSync(t *testing.T) {
	storetest.OnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	cn, synced := pastContentSyncWiki(t, true)
	ph := sharedtest.HoldPages(t, cn)
	ownList(t, ph, cn, "alice") // its registry is written durably, on its own
	before := len(synced())
	newTestTask(t, ph, cn, "alice", "Mine", true)
	seen := map[string]int{}
	for _, s := range synced()[before:] {
		if !strings.Contains(filepath.Base(s), ".tmp-") {
			seen[s]++
		}
	}
	for dir, n := range seen {
		if n != 1 {
			t.Errorf("%s synced %d times, want once: %q", dir, n, synced())
		}
	}
	if len(seen) == 0 {
		t.Errorf("no folder synced: %q", synced())
	}
}
