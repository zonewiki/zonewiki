// The format's readers check (step 6e, E0b and E8's proof folded into
// the dry run): for every file of the old head, who reads it now (the old
// layout's reading, access.OneStorePlaceOf) against who reads it where
// the plan lays it out (Moved, read as a running wiki under SpaceStores
// reads it, access.SpaceStoresPlaceOf), for every user and a visitor.
package reformat

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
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
// differ before and after, in the order of rels; none where every file
// keeps its readers. An error where any can't be told, never read as the
// same: no rels at all, a space's file that can't be read, a place whose
// readers the settings alone don't tell (access.PlaceReadersIn), a moved
// rel in no store. A renamed space's store is read under its old name,
// whose file the format writes under the new one as it is (spaceRenames),
// as the settings read now know it by the old.
func (pl *Plan) ReadersChanged(rels []string) ([]ReadersChange, error) {
	s := pl.settings
	if len(rels) == 0 {
		return nil, errors.New("the old head lists no file: whose readers stay can't be told")
	}
	if unread := access.SpaceFilesUnread(s); len(unread) > 0 {
		return nil, fmt.Errorf("%s can't be read: who reads its space can't be told", strings.Join(unread, ", "))
	}
	var changed []ReadersChange
	for _, rel := range rels {
		before, ok := access.PlaceReadersIn(s, access.OneStorePlaceOf(s, rel))
		if !ok {
			return nil, fmt.Errorf("who reads %s now can't be told", rel)
		}
		moved, at, kept, err := pl.readAt(rel)
		if err != nil {
			return nil, err
		}
		var after []string
		if kept {
			if after, ok = access.PlaceReadersIn(s, access.SpaceStoresPlaceOf(s, at)); !ok {
				return nil, fmt.Errorf("who would read %s at %s can't be told", rel, moved)
			}
		}
		if !slices.Equal(before, after) {
			changed = append(changed, ReadersChange{Rel: rel, Moved: moved, Before: before, After: after})
		}
	}
	return changed, nil
}

// readAt: where Moved lays the old rel out (false for one no space
// keeps), and that rel as the settings read now know its store: a
// renamed space's under its old key, any other as it is; an error for a
// renamed space whose old place has no store.
func (pl *Plan) readAt(rel string) (moved, at string, kept bool, err error) {
	key, _, rest, ok := pl.moved(rel)
	if !ok {
		return "", "", false, nil
	}
	moved, at = key+"/"+rest, key+"/"+rest
	if i := slices.IndexFunc(pl.Spaces, func(sp Space) bool { return sp.Key == key && sp.Renamed }); i >= 0 {
		old, ok := place.SpaceStores.Folder(pl.Spaces[i].Place)
		if !ok {
			return "", "", false, fmt.Errorf("the space renamed to %s has no store under its old name: who would read %s can't be told", key, rel)
		}
		at = old + "/" + rest
	}
	return moved, at, true, nil
}
