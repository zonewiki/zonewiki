// The access layer's names under the wiki's: the access layer is package
// access (go/internal/access), which the wiki embeds (Wiki's *access.Access);
// its types, functions, variables and constants that the wiki's code, its
// tests, the web, the tools (mcp) and main name as wiki.X or unqualified are
// forwarded here, so the move (4.3-M1) rewrote no call site outside the moved
// files. 4.3-M2 rewrites the wiki's own call sites to access.X and keeps here
// only what the web, the tools and main read as wiki.X.

package wiki

import (
	"fmt"
	"regexp"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// The access layer's types (package access).
type (
	// Asker: package access's Asker.
	Asker = access.Asker
	// AuthCode: package access's AuthCode.
	AuthCode = access.AuthCode
	// Choice: package access's Choice.
	Choice = access.Choice
	// Crumb: package access's Crumb.
	Crumb = access.Crumb
	// FolderTarget: package access's FolderTarget.
	FolderTarget = access.FolderTarget
	// Grant: package access's Grant.
	Grant = access.Grant
	// GrantTokens: package access's GrantTokens.
	GrantTokens = access.GrantTokens
	// GuideReading: package access's GuideReading.
	GuideReading = access.GuideReading
	// Less: package access's Less.
	Less = access.Less
	// Mark: package access's Mark.
	Mark = access.Mark
	// Owner: package access's Owner.
	Owner = access.Owner
	// OwnerHeld: package access's OwnerHeld.
	OwnerHeld = access.OwnerHeld
	// PastSeer: package access's PastSeer.
	PastSeer = access.PastSeer
	// Task: package access's Task.
	Task = access.Task
	// UnreadableTasks: package access's UnreadableTasks.
	UnreadableTasks = access.UnreadableTasks
)

// The access layer's constants (package access).
const (
	AccessLifetime  = access.AccessLifetime
	GuideSlug       = access.GuideSlug
	PrivateHomeText = access.PrivateHomeText
)

// The access layer's variables (package access): the same values, never
// assigned.
var (
	ErrGrantChanged error           = access.ErrGrantChanged
	ErrNoGrant      error           = access.ErrNoGrant
	ErrReadOnly     error           = access.ErrReadOnly
	GuideFiles      map[string]bool = access.GuideFiles
	ImportRE        *regexp.Regexp  = access.ImportRE
	NewFromRE       *regexp.Regexp  = access.NewFromRE
)

// AccountGone: package access's AccountGone.
func AccountGone(s *people.Settings, name string) bool { return access.AccountGone(s, name) }

// AsUser: package access's AsUser.
func AsUser(name string) Asker { return access.AsUser(name) }

// Deref: package access's Deref.
func Deref(text *string) string { return access.Deref(text) }

// EntryWords: package access's EntryWords.
func EntryWords(entries []people.SpaceEntry) []string { return access.EntryWords(entries) }

// FolderUser: package access's FolderUser.
func FolderUser(rel string) (string, bool) { return access.FolderUser(rel) }

// GroupHomeText: package access's GroupHomeText.
func GroupHomeText(group string) string { return access.GroupHomeText(group) }

// GroupNameTaken: package access's GroupNameTaken.
func GroupNameTaken(s *people.Settings, name string) bool { return access.GroupNameTaken(s, name) }

// GroupSpaceEntries: package access's GroupSpaceEntries.
func GroupSpaceEntries(s *people.Settings, g string) []people.SpaceEntry {
	return access.GroupSpaceEntries(s, g)
}

// GroupTakenMsg: package access's GroupTakenMsg.
func GroupTakenMsg(name string) said { return access.GroupTakenMsg(name) }

// GroupsNamed: package access's GroupsNamed.
func GroupsNamed(text string, known []string) ([]string, error) {
	return access.GroupsNamed(text, known)
}

// GuideAtTop: package access's GuideAtTop.
func GuideAtTop(name string) bool { return access.GuideAtTop(name) }

// HoldsFolders: package access's HoldsFolders.
func HoldsFolders(rel string) bool { return access.HoldsFolders(rel) }

// HomeText: package access's HomeText.
func HomeText(p place.Place) string { return access.HomeText(p) }

// KnownGroups: package access's KnownGroups.
func KnownGroups(s *people.Settings) []string { return access.KnownGroups(s) }

// LinkMark: package access's LinkMark.
func LinkMark(p place.Place) (string, string) { return access.LinkMark(p) }

// ListWords: package access's ListWords.
func ListWords(l people.MemberList) (fmt.Stringer, fmt.Stringer) { return access.ListWords(l) }

// MarkedAs: package access's MarkedAs.
func MarkedAs(p place.Place) (bool, string, string) { return access.MarkedAs(p) }

// MemberChoicesOf: package access's MemberChoicesOf.
func MemberChoicesOf(user Asker, s *people.Settings) ([]string, []string, bool) {
	return access.MemberChoicesOf(user, s)
}

// MemberWords: package access's MemberWords.
func MemberWords(entries []people.SpaceEntry) ([]string, error) { return access.MemberWords(entries) }

// Missing: package access's Missing.
func Missing(path string) bool { return access.Missing(path) }

// NamesAnd: package access's NamesAnd.
func NamesAnd(names []string) fmt.Stringer { return access.NamesAnd(names) }

// NamesOr: package access's NamesOr.
func NamesOr(names []string, most int) fmt.Stringer { return access.NamesOr(names, most) }

// NewAccess: package access's NewAccess.
func NewAccess(st *store.Store, catchUp func(paths []string), carry func(moved []taskfiles.Moved) []string) *access.Access {
	return access.NewAccess(st, catchUp, carry)
}

// NewFrom: package access's NewFrom.
func NewFrom(source place.Place) string { return access.NewFrom(source) }

// OneGroupName: package access's OneGroupName.
func OneGroupName(text string) (string, error) { return access.OneGroupName(text) }

// PlaceIcon: package access's PlaceIcon.
func PlaceIcon(p place.Place) string { return access.PlaceIcon(p) }

// PlaceName: package access's PlaceName.
func PlaceName(p place.Place) string { return access.PlaceName(p) }

// Prefixed: package access's Prefixed.
func Prefixed(folders []string, rest string) []string { return access.Prefixed(folders, rest) }

// PrivateSpaceHomeText: package access's PrivateSpaceHomeText.
func PrivateSpaceHomeText(title string) string { return access.PrivateSpaceHomeText(title) }

// PullTarget: package access's PullTarget.
func PullTarget(root string, guide string, spec string) (string, bool) {
	return access.PullTarget(root, guide, spec)
}

// SpacePlace: package access's SpacePlace.
func SpacePlace(name string) place.Place { return access.SpacePlace(name) }

// SpaceTopByName: package access's SpaceTopByName.
func SpaceTopByName(folder string) bool { return access.SpaceTopByName(folder) }

// SpacesFolderKey: package access's SpacesFolderKey.
func SpacesFolderKey(key string) bool { return access.SpacesFolderKey(key) }

// StrictRegistry: package access's StrictRegistry.
func StrictRegistry(file string, rel string) (*taskfiles.Registry, error) {
	return access.StrictRegistry(file, rel)
}

// UploadedBy: package access's UploadedBy.
func UploadedBy(user Asker, by string) bool { return access.UploadedBy(user, by) }

// UsersNamed: package access's UsersNamed.
func UsersNamed(s *people.Settings, text string) ([]string, error) { return access.UsersNamed(s, text) }

// FoldersWithin: package access's FoldersWithin.
func FoldersWithin(file string) []string { return access.FoldersWithin(file) }

// GroupHomeSlug: package access's GroupHomeSlug.
func GroupHomeSlug(group string) string { return access.GroupHomeSlug(group) }

// GroupHomeURL: package access's GroupHomeURL.
func GroupHomeURL(group string) string { return access.GroupHomeURL(group) }

// HomeURL: package access's HomeURL.
func HomeURL(p place.Place) string { return access.HomeURL(p) }

// ReplaceName: package access's ReplaceName.
func ReplaceName(msg string, name string, as string) string { return access.ReplaceName(msg, name, as) }

// SameHash: package access's SameHash.
func SameHash(a string, b string) bool { return access.SameHash(a, b) }

// SpaceKey: package access's SpaceKey.
func SpaceKey(p place.Place) string { return access.SpaceKey(p) }
