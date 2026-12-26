// Storage: the settings upload-max (the biggest upload) and storage-max
// (how much the wiki may hold), their sizes ("25MB"), and what the wiki
// holds as storage-max counts it.

package store

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// FormatSize: n bytes for a message: "100 MB", "1.5 GB", "512 bytes".
// Open to the doors as a pure function.
//
//zone:door
func FormatSize(n int64) string {
	units := []string{"KB", "MB", "GB", "TB"}
	if n < 1<<10 {
		return fmt.Sprintf("%d bytes", n)
	}
	v, unit := float64(n)/(1<<10), units[0]
	for _, u := range units[1:] {
		if v < 1<<10 {
			break
		}
		v, unit = v/(1<<10), u
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f %s", v, unit)
	}
	return fmt.Sprintf("%.1f %s", v, unit)
}

// usageEvery: how old the figure may be; usageRecheck: how soon a figure
// that says full may be walked again (fresh), so a client asking over and
// over in a full wiki doesn't make a walk each time.
var usageEvery, usageRecheck = time.Minute, 5 * time.Second

// UsedBytes: what the wiki holds, a figure at most usageEvery old (plus
// what was added since); fresh: at most usageRecheck old. An error where
// the walk can't tell (a folder it can't read): never a smaller figure,
// and none kept, so the next call walks again.
// Open to accesstest for the layers' tests, which read the bytes held.
//
//zone:door accesstest
func (st *Store) UsedBytes(fresh bool) (int64, error) {
	st.used.Lock()
	defer st.used.Unlock()
	age := time.Since(st.used.at)
	if st.used.at.IsZero() || age > usageEvery || fresh && age > usageRecheck {
		n, err := st.contentSize(context.Background())
		if err != nil {
			st.used.at = time.Time{}
			return 0, err
		}
		st.used.bytes, st.used.at = n, time.Now()
	}
	return st.used.bytes, nil
}

// contentSize: what the wiki holds now: its stores (storesSize), and what
// lies in its folder beside them (gitstore.SizeBeside), as a removed
// user's spaces do, which no store is kept in any more. A store's folder
// is skipped there only where the table lists it before and after the
// stores were asked: one that came or went meanwhile is counted twice
// rather than not at all. The store openStore names
// (SQLite, a wiki kept whole: D5) is its files' size on disk, as before
// the router: its database keeps every old version and a deleted page's
// bytes, so a delete doesn't lower the figure and delete and upload
// again can't take the files past storage-max.
func (st *Store) contentSize(ctx context.Context) (int64, error) {
	if openStore != nil {
		return gitstore.SizeOf(ctx, st.Cfg.Data)
	}
	before, err := st.storeKeys()
	if err != nil { // not a size of 0: no stores read as nothing kept
		return 0, err
	}
	kept, err := st.storesSize(ctx)
	if err != nil {
		return 0, err
	}
	after, err := st.storeKeys()
	if err != nil {
		return 0, err
	}
	beside, err := gitstore.SizeBeside(ctx, st.Cfg.Data, func(rel string) bool {
		key := storage.StoreKey(rel)
		return rel == OldFormatFileName || slices.Contains(before, key) && slices.Contains(after, key)
	})
	return kept + beside, err
}

// storesSize: what the wiki's stores hold now (router.Size, the sum):
// OpenPages' router's; before OpenPages opened it, one opened on
// readRules for this question alone (openBare) and closed after it, as
// the store's own reads do (openedStore).
func (st *Store) storesSize(ctx context.Context) (int64, error) {
	st.pageStore.Lock()
	r := st.pageStore.router
	if st.pageStore.data != st.Cfg.Data {
		r = nil
	}
	st.pageStore.Unlock()
	if r != nil {
		return r.Size(ctx)
	}
	// A table that refuses fails it: no stores read as nothing kept is no 0.
	r = router.New(st.StoreOf, st.routerKeys(), st.openBare, readRules).WithWay(st.storeWay)
	defer closeRouter(r)
	return r.Size(ctx)
}

// ForgetUsage: the wiki holds less (a page deleted): the next check walks
// it, so the room counts at once.
// Open to accesstest for the layers' tests, which read the bytes held.
//
//zone:door accesstest
func (st *Store) ForgetUsage() {
	st.used.Lock()
	st.used.at = time.Time{}
	st.used.Unlock()
}

// Added: a write Added n bytes (an upload, a new page).
func (st *Store) Added(n int64) {
	st.used.Lock()
	st.used.bytes += n
	st.used.Unlock()
}

// CheckRoom: refused (RefusedFull) when adding n bytes would take the wiki
// past storage-max. Only what makes something new asks: an upload, a new
// page or note; an edit to a page never does, so typing is never refused.
// What adds nothing (an upload replacing a bigger file) always fits. A
// figure that says full is walked again first (at most every usageRecheck),
// so a file deleted on disk counts within seconds; one deleted through
// Zonewiki at once (ForgetUsage). A size that can't be told (UsedBytes'
// error) refuses as well, logged: never taken as room.
// Open to web as a yes or a refusal, no page.
//
//zone:door web
func (st *Store) CheckRoom(n int64) error {
	max := st.Settings().StorageMax
	if max == 0 || n <= 0 {
		return nil
	}
	holds, err := st.UsedBytes(false)
	if err == nil && holds+n > max {
		holds, err = st.UsedBytes(true)
	}
	if err != nil {
		oplog.Logf("storage-max: %v", err)
		return refusal.RefuseAs(refusal.RefusedFull, msgStorageUntold, FormatSize(max))
	}
	if holds+n <= max {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedFull, msgStorageFull, FormatSize(holds), FormatSize(max))
}
