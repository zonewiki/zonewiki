// What a web change answers itself, not by its dialog.

package web

import (
	"errors"
	"net/http"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// saidItself: err is of a change across spaces that stopped with what it
// moves in both places (taskfiles.InBoth), or refused as git takes nothing of
// a file of it (access.ErrIgnored) or a folder of it can't be written in
// (store.FolderError), which its dialog can't tell from the names
// typed: answered here in its own words, never by an address that says it,
// which would say it again later, to anyone. False, nothing answered, for
// any other.
func saidItself(w http.ResponseWriter, err error) bool {
	pe, ok := refusal.RefusalOf(err)
	if !ok || !errors.Is(err, taskfiles.ErrInBoth) && !errors.Is(err, access.ErrIgnored) && !errors.Is(err, store.FolderError{}) {
		return false
	}
	http.Error(w, pe.Text(), refusalStatus(pe.Kind))
	return true
}
