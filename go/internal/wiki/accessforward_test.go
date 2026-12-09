// The access layer's names wiki's tests use under their names from before
// the move (4.3-M1); exported in package access for them alone. 4.3-M3
// moves the tests that need them into package access.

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

func inMainFolder(rel string) bool    { return access.InMainFolder(rel) }
func namesList(msg, name string) bool { return access.NamesList(msg, name) }
func saysListCameTo(msg, name string, owner Owner) bool {
	return access.SaysListCameTo(msg, name, owner)
}
