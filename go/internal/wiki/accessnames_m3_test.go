// The access layer's names the wiki's tests that 4.3-M3 takes (its
// files, accessforward_test.go's list) still name unqualified on 4.3-M2's
// branch, where accessnames.go keeps only what the web, the tools and main
// read. M3 writes them access.X; this file goes at the join of M2 and M3.

package wiki

import (
	"zonewiki/internal/access"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

const (
	MsgVisitor      = access.MsgVisitor
	MsgSpaceGuide   = access.MsgSpaceGuide
	PrivateHomeText = access.PrivateHomeText
)

func FoldersWithin(file string) []string       { return access.FoldersWithin(file) }
func GroupHomeText(group string) string        { return access.GroupHomeText(group) }
func HomeText(p Place) string                  { return access.HomeText(p) }
func PlaceIcon(p Place) string                 { return access.PlaceIcon(p) }
func PlaceName(p Place) string                 { return access.PlaceName(p) }
func PrivateSpaceHomeText(title string) string { return access.PrivateSpaceHomeText(title) }
func ReplaceName(msg, name, as string) string  { return access.ReplaceName(msg, name, as) }
func SpacePlace(name string) Place             { return access.SpacePlace(name) }
func UploadedBy(user Asker, by string) bool    { return access.UploadedBy(user, by) }

func NewAccess(st *store.Store, catchUp func(paths []string), carry func(moved []taskfiles.Moved) []string) *access.Access {
	return access.NewAccess(st, catchUp, carry)
}
