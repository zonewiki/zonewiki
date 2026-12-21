// The format's readers check (step 6e, E0b and E8's proof): for every
// file of the old head, who reads it now (the wiki's settings, the old
// layout's reading, access.OneStorePlaceOf) against who reads it where
// the plan lays it out (Moved), under the settings the stage wrote, as a
// running wiki under SpaceStores reads it (access.SpaceStoresPlaceOf),
// for every user and a visitor.
package reformat

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// ReadersChange: a file of the old head whose readers the format would
// change: its rel, where Moved lays it out ("" for one no space keeps),
// who reads it now and who would there (users A–Z, then store.Visitor
// where a visitor does; none for one no space keeps).
type ReadersChange struct {
	Rel, Moved    string
	Before, After []string
}

// ReadersChanged: each of rels (the old head's files) whose readers
// differ before (the plan's settings, the wiki's now) and after (the
// settings after, as the format writes them: the stage's .zone), in the
// order of rels; none where every file keeps its readers. An error where
// any can't be told, never read as the same: no rels at all, no settings
// after, a space's file that can't be read on either side, a place whose
// readers the settings alone don't tell (access.PlaceReadersIn).
func (pl *Plan) ReadersChanged(rels []string, after *people.Settings) ([]ReadersChange, error) {
	s := pl.settings
	if len(rels) == 0 {
		return nil, errors.New("the old head lists no file: whose readers stay can't be told")
	}
	if after == nil {
		return nil, errors.New("there are no settings as the format writes them: who would read the files can't be told")
	}
	for _, side := range []*people.Settings{s, after} {
		if unread := access.SpaceFilesUnread(side); len(unread) > 0 {
			return nil, fmt.Errorf("%s can't be read: who reads its space can't be told", strings.Join(unread, ", "))
		}
	}
	var changed []ReadersChange
	for _, rel := range rels {
		before, ok := access.PlaceReadersIn(s, access.OneStorePlaceOf(s, rel))
		if !ok {
			return nil, fmt.Errorf("who reads %s now can't be told", rel)
		}
		moved, kept := pl.Moved(rel)
		var readers []string
		if kept {
			if readers, ok = access.PlaceReadersIn(after, access.SpaceStoresPlaceOf(after, moved)); !ok {
				return nil, fmt.Errorf("who would read %s at %s can't be told", rel, moved)
			}
		}
		if !slices.Equal(before, readers) {
			changed = append(changed, ReadersChange{Rel: rel, Moved: moved, Before: before, After: readers})
		}
	}
	return changed, nil
}
