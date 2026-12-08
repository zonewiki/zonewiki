// Storage: the settings upload-max (the biggest upload) and storage-max
// (how much the wiki may hold), their sizes ("25MB"), and what the wiki
// holds as storage-max counts it.

package store

import (
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"time"
	"zonewiki/internal/refusal"
)

// FormatSize: n bytes for a message: "100 MB", "1.5 GB", "512 bytes".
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

// usageEvery: how old the figure may be; UsageRecheck: how soon a figure
// that says full may be walked again (fresh), so a client asking over and
// over in a full wiki doesn't make a walk each time.
var usageEvery, UsageRecheck = time.Minute, 5 * time.Second

// UsedBytes: what the wiki holds, a figure at most usageEvery old (plus
// what was added since); fresh: at most UsageRecheck old.
func (st *Store) UsedBytes(fresh bool) int64 {
	st.used.Lock()
	defer st.used.Unlock()
	age := time.Since(st.used.at)
	if st.used.at.IsZero() || age > usageEvery || fresh && age > UsageRecheck {
		st.used.bytes, st.used.at = st.walkUsage(), time.Now()
	}
	return st.used.bytes
}

// ForgetUsage: the wiki holds less (a page deleted): the next check walks
// it, so the room counts at once.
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

func (st *Store) walkUsage() int64 {
	state := filepath.Base(StateDirIn(st.Cfg.Data))
	var total int64
	_ = filepath.WalkDir(st.Cfg.Data, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // gone meanwhile, or unreadable: not counted
		}
		if d.IsDir() {
			if filepath.Dir(p) == filepath.Clean(st.Cfg.Data) && (d.Name() == ".git" || d.Name() == state) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// CheckRoom: refused (RefusedFull) when adding n bytes would take the wiki
// past storage-max. Only what makes something new asks: an upload, a new
// page or note; an edit to a page never does, so typing is never refused.
// What adds nothing (an upload replacing a bigger file) always fits. A
// figure that says full is walked again first (at most every UsageRecheck),
// so a file deleted on disk counts within seconds; one deleted through
// Zonewiki at once (ForgetUsage).
func (st *Store) CheckRoom(n int64) error {
	max := st.Settings().StorageMax
	if max == 0 || n <= 0 {
		return nil
	}
	holds := st.UsedBytes(false)
	if holds+n > max {
		holds = st.UsedBytes(true)
	}
	if holds+n <= max {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedFull, msgStorageFull, FormatSize(holds), FormatSize(max))
}
