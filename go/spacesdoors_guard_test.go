package main

// spacesForDoors: the names declared at package spaces' top that the doors
// (web, mcp, main, wikitest, and every other package but the wiki and
// spaces itself) may name as spaces.X. They are the 38 names the wiki
// forwarded to them as wiki.X (spacesnames.go, gone since Wiki holds its
// Spaces as a named field), each used by a door: the types a door is
// handed or shows, the settings file's edits the admin page and the
// commands make, a transfer's file names and the limits a page says.
// Spaces' methods and fields aren't listed: a door reaches them on the
// wiki's own Spaces (wk.Spaces.X), as it reached them as wk.X before.
var spacesForDoors = []string{
	// Types a door is handed by the wiki's operations, or shows.
	"ListedSpace", "MemberNames", "PrivateClosed", "SettingsRefused", "ShareTarget", "ShownAsk", "SpaceChange", "SpaceShown", "WelcomeLink",
	// An error a door tells apart, constants a door spells (a log's file,
	// a space's folder, what ending a space does with its pages, a limit).
	"ErrTooManySignups", "LinksPerHour", "SpaceFilesFolder", "SpacesLogFile",
	// Pure functions of the settings and their file a door reads or edits
	// with (the admin page, the commands, sign-up and the reset mail).
	"DomainAllowed", "DropOwner", "GroupLine", "LeftGroup", "OrList", "ParseSpaceEntries", "ResetTarget",
	"SetGroups", "SetIncludes", "SetOwners", "SetUserDisabled", "SetUserRole", "SettingsOf", "SignupWho",
	"SpaceEntriesText", "SpaceNameOf",
	// The file a private space's Close and Reopen name it by (EndSpaceOp).
	"HomeFile", "PrivateSpaceFile",
	// A link's name, check and address (the commands and the links' page).
	"LinkFor", "LinkHolds", "LinkURL",
	// A transfer's spaces' files (transferstate.go), and the type of what
	// it takes of one, which its helper is handed: text and flags, no list.
	"ImportedFile",
	"ImportedPrivateSpaceFile", "ImportedSpaceFile", "MayBeTombstone", "ImportedSpacesLog", "IsPrivateSpaceFile",
	"IsPrivateSpacesFolder", "IsSpaceFile", "SpaceFileOf",
	// How far an adopt got before its rerun (AdoptSpaceChecks' at), which
	// zonewiki space adopt spells from its journal.
	"AdoptFirst", "AdoptInSwitch", "AdoptListing",
}

// spacesNotForDoors: the rest of package spaces' exported top-level names,
// which only the wiki (and spaces' own code and tests) may name.
var spacesNotForDoors = []string{
	// The constructor and the type: a door that made a Spaces of its own
	// (spaces.New, or &spaces.Spaces{}) would have fresh hourly caps on
	// sign-ups, resets and links and its own links' and removed users'
	// locks, so it could pass the limits and the locks the wiki's Spaces
	// holds. A door uses the wiki's, wk.Spaces, without naming its type.
	"New", "Spaces",
	// Exported for the wiki's tests, or by spaces for its own: no door
	// names them, and a door asks the wiki's operation that does.
	"CheckSpaceEntries", "MadeByAdmin", "RenameGroupInFile", "ResetMailable",
	// The type of adopt's refusals (AdoptSpaceChecks): zonewiki space adopt
	// reads its fields without naming it; nor the type of AdoptFirst and
	// the rest, which it spells as constants.
	"AdoptRefusal", "AdoptResume",
}
