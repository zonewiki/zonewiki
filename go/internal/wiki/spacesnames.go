// Spaces' names the packages above the wiki read through it: the web, the
// tools (mcp) and main name them wiki.X. Spaces is package spaces
// (go/internal/spaces), which Wiki embeds beside content, search and news;
// its methods and fields come by promotion. The wiki's own code names
// package spaces. Each name here is used above the wiki
// (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import "zonewiki/internal/spaces"

// Spaces' types (package spaces).
type (
	// ListedSpace: package spaces's ListedSpace.
	ListedSpace = spaces.ListedSpace
	// MemberNames: package spaces's MemberNames.
	MemberNames = spaces.MemberNames
	// SettingsRefused: package spaces's SettingsRefused.
	SettingsRefused = spaces.SettingsRefused
	// ShareTarget: package spaces's ShareTarget.
	ShareTarget = spaces.ShareTarget
	// ShownAsk: package spaces's ShownAsk.
	ShownAsk = spaces.ShownAsk
	// SpaceChange: package spaces's SpaceChange.
	SpaceChange = spaces.SpaceChange
	// SpaceShown: package spaces's SpaceShown.
	SpaceShown = spaces.SpaceShown
	// WelcomeLink: package spaces's WelcomeLink.
	WelcomeLink = spaces.WelcomeLink
)

// Spaces' errors (package spaces).
var (
	// ErrTooManySignups: package spaces's ErrTooManySignups.
	ErrTooManySignups = spaces.ErrTooManySignups
)

// Spaces' constants (package spaces).
const (
	// LinksPerHour: package spaces's LinksPerHour.
	LinksPerHour = spaces.LinksPerHour
	// SpaceFilesFolder: package spaces's SpaceFilesFolder.
	SpaceFilesFolder = spaces.SpaceFilesFolder
	// SpacePagesDelete: package spaces's SpacePagesDelete.
	SpacePagesDelete = spaces.SpacePagesDelete
	// SpacesLogFile: package spaces's SpacesLogFile.
	SpacesLogFile = spaces.SpacesLogFile
)

// Spaces' functions (package spaces).
var (
	// DomainAllowed: package spaces's DomainAllowed.
	DomainAllowed = spaces.DomainAllowed
	// DropOwner: package spaces's DropOwner.
	DropOwner = spaces.DropOwner
	// GroupLine: package spaces's GroupLine.
	GroupLine = spaces.GroupLine
	// ImportedPrivateSpaceFile: package spaces's ImportedPrivateSpaceFile.
	ImportedPrivateSpaceFile = spaces.ImportedPrivateSpaceFile
	// ImportedSpaceFile: package spaces's ImportedSpaceFile.
	ImportedSpaceFile = spaces.ImportedSpaceFile
	// ImportedSpacesLog: package spaces's ImportedSpacesLog.
	ImportedSpacesLog = spaces.ImportedSpacesLog
	// IsPrivateSpaceFile: package spaces's IsPrivateSpaceFile.
	IsPrivateSpaceFile = spaces.IsPrivateSpaceFile
	// IsPrivateSpacesFolder: package spaces's IsPrivateSpacesFolder.
	IsPrivateSpacesFolder = spaces.IsPrivateSpacesFolder
	// IsSpaceFile: package spaces's IsSpaceFile.
	IsSpaceFile = spaces.IsSpaceFile
	// LeftGroup: package spaces's LeftGroup.
	LeftGroup = spaces.LeftGroup
	// LinkFor: package spaces's LinkFor.
	LinkFor = spaces.LinkFor
	// LinkHolds: package spaces's LinkHolds.
	LinkHolds = spaces.LinkHolds
	// LinkURL: package spaces's LinkURL.
	LinkURL = spaces.LinkURL
	// OrList: package spaces's OrList.
	OrList = spaces.OrList
	// ParseSpaceEntries: package spaces's ParseSpaceEntries.
	ParseSpaceEntries = spaces.ParseSpaceEntries
	// ResetTarget: package spaces's ResetTarget.
	ResetTarget = spaces.ResetTarget
	// SetGroups: package spaces's SetGroups.
	SetGroups = spaces.SetGroups
	// SetIncludes: package spaces's SetIncludes.
	SetIncludes = spaces.SetIncludes
	// SetOwners: package spaces's SetOwners.
	SetOwners = spaces.SetOwners
	// SetUserDisabled: package spaces's SetUserDisabled.
	SetUserDisabled = spaces.SetUserDisabled
	// SetUserRole: package spaces's SetUserRole.
	SetUserRole = spaces.SetUserRole
	// SettingsOf: package spaces's SettingsOf.
	SettingsOf = spaces.SettingsOf
	// SignupWho: package spaces's SignupWho.
	SignupWho = spaces.SignupWho
	// SpaceEntriesText: package spaces's SpaceEntriesText.
	SpaceEntriesText = spaces.SpaceEntriesText
	// SpaceNameOf: package spaces's SpaceNameOf.
	SpaceNameOf = spaces.SpaceNameOf
)
