// The access layer's names the packages above the wiki read through it: the
// web, the tools (mcp) and main name them wiki.X. The access layer is package
// access (go/internal/access), which Wiki embeds; web and mcp may not import
// it (layers_guard_test.go), which would open its package-level functions to
// them past the wiki's operations and TestOnlyTheWikiAsksTheAccessLayer, and
// main keeps to the wiki's names as they do. The wiki's own code names
// package access. Each name here is used above the wiki
// (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import (
	"regexp"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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
	// Task: package access's Task.
	Task = access.Task
)

// The access layer's constants (package access).
const (
	AccessLifetime = access.AccessLifetime
	GuideSlug      = access.GuideSlug
)

// The access layer's variables (package access): the same values, never
// assigned.
var (
	ErrGrantChanged error           = access.ErrGrantChanged
	ErrNoGrant      error           = access.ErrNoGrant
	GuideFiles      map[string]bool = access.GuideFiles
	ImportRE        *regexp.Regexp  = access.ImportRE
	NewFromRE       *regexp.Regexp  = access.NewFromRE
)

// AsUser: package access's AsUser.
func AsUser(name string) Asker { return access.AsUser(name) }

// GroupNameTaken: package access's GroupNameTaken.
func GroupNameTaken(s *people.Settings, name string) bool { return access.GroupNameTaken(s, name) }

// GroupTakenMsg: package access's GroupTakenMsg.
func GroupTakenMsg(name string) said { return access.GroupTakenMsg(name) }

// GroupsNamed: package access's GroupsNamed.
func GroupsNamed(text string, known []string) ([]string, error) {
	return access.GroupsNamed(text, known)
}

// GuideAtTop: package access's GuideAtTop.
func GuideAtTop(name string) bool { return access.GuideAtTop(name) }

// KnownGroups: package access's KnownGroups.
func KnownGroups(s *people.Settings) []string { return access.KnownGroups(s) }

// LinkMark: package access's LinkMark.
func LinkMark(p place.Place) (string, string) { return access.LinkMark(p) }

// MarkedAs: package access's MarkedAs.
func MarkedAs(p place.Place) (bool, string, string) { return access.MarkedAs(p) }

// NewFrom: package access's NewFrom.
func NewFrom(source place.Place) string { return access.NewFrom(source) }

// OneGroupName: package access's OneGroupName.
func OneGroupName(text string) (string, error) { return access.OneGroupName(text) }

// PullTarget: package access's PullTarget.
func PullTarget(root string, guide string, spec string) (string, bool) {
	return access.PullTarget(root, guide, spec)
}

// GroupHomeSlug: package access's GroupHomeSlug.
func GroupHomeSlug(group string) string { return access.GroupHomeSlug(group) }

// GroupHomeURL: package access's GroupHomeURL.
func GroupHomeURL(group string) string { return access.GroupHomeURL(group) }

// HomeURL: package access's HomeURL.
func HomeURL(p place.Place) string { return access.HomeURL(p) }

// SameHash: package access's SameHash.
func SameHash(a string, b string) bool { return access.SameHash(a, b) }

// SpaceKey: package access's SpaceKey.
func SpaceKey(p place.Place) string { return access.SpaceKey(p) }
