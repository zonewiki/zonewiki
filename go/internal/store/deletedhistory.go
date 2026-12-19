// What the history says about files taken away: the commits that deleted
// a file or renamed it, and the file's last text before (Deleted Pages,
// docs/spec/navigation.md, reads its pages from them). Facts only: which
// of them are pages, whose place they left and who may read them is
// content's and access's. Each asks the git store's History
// (storage.History's Deleted, Change, TextAt), within GitTimeout.

package store

import (
	"errors"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// Removal: a commit that took a file away: deleted it, or renamed it (To,
// its new path), with its first parent (whose tree has the file's last
// text) and its day (YYYY-MM-DD, in the wiki's timezone).
type Removal struct{ Sha, Parent, Date, Path, To string }

// removalOf: the history's removal rm as a Removal, its day in zone.
func (st *Store) removalOf(rm storage.Removal) Removal {
	return Removal{Sha: string(rm.Version), Parent: string(rm.Parent), Date: rm.At.In(st.Zone()).Format("2006-01-02"),
		Path: rm.Rel, To: rm.To}
}

// RemovedTexts: each removal's file (Path) as its Parent has it ("" where
// that has none, and for a name with a line break), all read in one go:
// the removals of the folders they lie directly in, with their texts
// (storage.History's Deleted). ok false where the history couldn't read
// one, or has no such removal in HEAD's line (any longer): the others'
// texts given.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) RemovedTexts(rs []Removal) (texts []string, ok bool) {
	texts, ok = make([]string, len(rs)), true
	asked := map[string][]int{} // each removal's indexes in rs
	var dirs []string
	for i, rm := range rs {
		if key := rm.Parent + ":" + rm.Path; !strings.ContainsAny(key, "\n\r") {
			asked[key] = append(asked[key], i)
			dirs = append(dirs, strings.TrimSuffix(path.Dir(rm.Path), "."))
		}
	}
	if len(asked) == 0 {
		return texts, true
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return texts, false
	}
	defer cancel()
	found := map[string]bool{}
	slices.Sort(dirs)
	err = h.Deleted(ctx, storage.DeletedAsk{In: storage.In(slices.Compact(dirs)...), Texts: true}, func(rm storage.Removal) bool {
		key := string(rm.Parent) + ":" + rm.Rel
		if _, is := asked[key]; is && !found[key] {
			found[key] = true
			for _, i := range asked[key] {
				texts[i] = rm.Text
			}
			ok = ok && (rm.TextErr == nil || errors.Is(rm.TextErr, storage.ErrNotExist))
		}
		return true
	})
	return texts, ok && err == nil && len(found) == len(asked)
}

// Removed: whether the commit sha took the file rel away (its first parent
// has it, sha hasn't), where to (to, its new path; "" for a deletion), and
// rel's last version before sha (the newest commit in its first parent's
// line that changed rel). ok false otherwise, for a sha that isn't a
// commit id, and where the history couldn't say whether sha has rel (a
// failed read is no "absent") or where it went.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) Removed(sha, rel string) (to, version string, ok bool) {
	if !history.ShaRE.MatchString(sha) {
		return "", "", false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return "", "", false
	}
	defer cancel()
	c, err := h.Change(ctx, storage.Version(sha))
	if err != nil || len(c.Parents) == 0 {
		return "", "", false
	}
	if _, err := h.TextAt(ctx, c.ID, rel); !errors.Is(err, storage.ErrNotExist) {
		return "", "", false // sha has it, or couldn't say
	}
	if _, err := h.TextAt(ctx, c.Parents[0], rel); err != nil {
		return "", "", false
	}
	for _, f := range c.Files {
		if f.How == storage.Moved && f.From == rel {
			to = f.Rel
		}
	}
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: c.Parents[0], Max: 1}, func(v storage.Change) bool {
		version = string(v.ID)
		return false
	})
	if err != nil || version == "" {
		return "", "", false
	}
	return to, version, true
}
