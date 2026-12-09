// The access layer's names wiki's tests use under their names from before
// the move (4.3-M1); exported in package access for them alone. The tests
// that use them stayed in the wiki when 4.3-M3 moved the others to package
// access (they make spaces, lists or commits through the wiki).

package wiki

import "zonewiki/internal/access"

// The access layer's texts only the wiki's tests name (package access's
// catalog, messages.go).
const (
	msgGuide             = access.MsgGuide
	msgListChangedHidden = access.MsgListChangedHidden
	msgSpaceReadsOnly    = access.MsgSpaceReadsOnly
)

const (
	mixedPastFile  = access.MixedPastFile
	mixedPastRetry = access.MixedPastRetry
)

func namesList(msg, name string) bool { return access.NamesList(msg, name) }
func saysListCameTo(msg, name string, owner Owner) bool {
	return access.SaysListCameTo(msg, name, owner)
}
