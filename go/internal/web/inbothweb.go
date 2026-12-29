// What a web move across spaces that stopped says.

package web

import (
	"errors"
	"net/http"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// saidInBoth: err is of a change across spaces that stopped with what it
// moves in both places (taskfiles.InBoth), answered here in its own words:
// never by an address that says it, which would say it again later, to
// anyone. False, nothing answered, for any other.
func saidInBoth(w http.ResponseWriter, err error) bool {
	pe, ok := refusal.RefusalOf(err)
	if !ok || !errors.Is(err, taskfiles.ErrInBoth) {
		return false
	}
	http.Error(w, pe.Text(), refusalStatus(pe.Kind))
	return true
}
