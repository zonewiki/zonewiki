// Messages of people: the names of users and groups, the spaces' member
// lists and files, and whom a task can be given to, which the settings
// file's parser and the space book say and the wiki's refusals repeat. The
// people's part of the catalog (go/guards/messages_guard_test.go holds it as the
// wiki's messages*.go), in the order of their calls.

package people

import "zonewiki/internal/said"

// A group's name and the name no group may have (GroupNameWhy,
// NoGroupsName).
const (
	MsgGroupNameInvalid said.Message = "\"%s\" isn't a group's name: %s."
	// MsgGroupNameRule: what a group's name is, as every refusal of one
	// says it, and the commands and the settings file's errors too.
	MsgGroupNameRule said.Message = "lowercase letters, digits and hyphens, at most 40"
	// msgGroupNameEveryone: the name no group may have (NoGroupsWord).
	msgGroupNameEveryone said.Message = "\"%s\" can't be a group's name: a task list for everyone is a shared list, and everyone on a member list means every user. Choose another."
)

// A name that can't be a user's (ReservedNameMsg, users.go): the visitors'
// name, or one a task's assignee means otherwise.
const (
	msgUserNameVisitor  said.Message = "\"%s\" can't be a user name: a public wiki's visitors change pages as \"%s\", and a user's changes would look like theirs. Choose another."
	msgUserNameReserved said.Message = "\"%s\" can't be a user name: for a task's assignee, \"me\" means whoever is signed in and \"none\" no one. Choose another."
	msgUserNameKept     said.Message = "\"%s\" can't be a user name: in a space's member list everyone means every user and admins the admins. Choose another."
)

// A space's member list and its file (ParseSpaceEntry, ReadSpace).
const (
	MsgSpaceEntryBad   said.Message = "\"%s\" isn't an entry of a member list: a user's name, @group, everyone or admins, with :reads, :writes or :owns (everyone never owns)."
	MsgSpaceEntryTwice said.Message = "%s is in the list twice: give each one entry, with the role it should have."
	MsgSpaceFileBroken said.Message = "%s can't be read (%s): fix it by hand first, so that nothing it says is lost."
)

// Who a task can't be given to (NotAssignable, users.go).
const (
	msgTaskAssigneeNotUser  said.Message = "\"%s\" is not a user of this wiki"
	msgTaskAssigneePending  said.Message = "%s's account is waiting for an admin's approval"
	msgTaskAssigneeDisabled said.Message = "%s's account is disabled"
	msgTaskAssigneeViewer   said.Message = "%s is a viewer, and a viewer can't change tasks"
)
