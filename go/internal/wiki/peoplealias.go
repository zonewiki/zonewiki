// The people's types, package people's, under the wiki's names.

package wiki

import "zonewiki/internal/people"

// Who the people are, the settings they are read from, the spaces' files
// and member lists are package people's, which knows no wiki and no
// asker's limits; who is in a place for an asker, who may see and change
// what, and what a space's change writes are in internal/access: membership.go,
// access.go and spacefile.go.
type (
	// Settings: the settings file as read, with the spaces' files
	// (Wiki.Settings, SettingsUnder).
	Settings = people.Settings
	// User: a user of the settings.
	User = people.User
	// Space: a space's file as read (Wiki.Space, MainSpace).
	Space = people.Space
	// SpaceEntry: an entry of a space's member list (SetSpaceMembers).
	SpaceEntry = people.SpaceEntry
	// spaceLogLine: a line of the spaces' log.
	spaceLogLine = people.SpaceLogLine
)
