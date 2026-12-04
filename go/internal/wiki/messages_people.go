// Messages of people: groups (groups.go), signing up (signup.go) and the
// admin's users page (admin.go), in the order of their calls.

package wiki

// A group's name and the groups a group includes (GroupsNamed, OneGroupName).
const (
	msgGroupNameInvalid message = "\"%s\" isn't a group's name: %s."
	// MsgGroupNameRule: what a group's name is, as every refusal of one
	// says it, and the commands and the settings file's errors too.
	MsgGroupNameRule message = "lowercase letters, digits and hyphens, at most 40"
	msgNoGroup       message = "There is no group called %s. A group is made on Groups first."
	// msgGroupNameEveryone: the name no group may have (noGroupsName).
	msgGroupNameEveryone message = "\"%s\" can't be a group's name: a task list for everyone is a shared list, and in:everyone in search means the shared wiki. Choose another."
	// msgGroupNameKept: the other names no group may have (GroupNameKept).
	msgGroupNameKept message = "\"%s\" can't be a group's name: private, main, everyone, admins and shared stand for places and people wherever a space, its lists or its members are named. Choose another."
)

// The people named for a group (usersNamed, MakeGroupOp).
const (
	msgGroupNotUser message = "\"%s\" is not a user of this wiki."
)

// Changing who is in a group (GroupPeopleOp).
const (
	msgGroupKeepsOwner message = "A group keeps an owner: name who takes it over before you take yourself out."
)

// Renaming a group (RenameGroupOp).
const (
	msgGroupAlreadyCalled message = "The group is called %s already."
)

// What keeps a group from going (GroupKept).
const (
	msgGroupIncludedIn message = "The group %s is made of %s among others: an admin takes it out of %s first, or removes it."
)

// Making a group of groups (groupIncludesRoute).
const (
	MsgGroupExists message = "There is a group %s already. What it includes is under its Manage…."
)

// Signing up with a welcome link (UseSignup, signup.go).
const (
	msgSignupNameInvalid  message = "Use lowercase letters, digits and hyphens for your user name (e.g. alice, mary-ann)."
	msgSignupNameTaken    message = "The user name %s is taken: choose another."
	msgSignupAddressTaken message = "There is an account with your address already: sign in with it."
)

// Disabling a user (userDisableRoute, admin.go).
const (
	MsgAdminNoDisablingSelf message = "not changed: you can't disable yourself here. Another admin can."
)

// Removing a user (userRemoveRoute, admin.go).
const (
	MsgAdminNoRemovingSelf message = "not changed: you can't remove yourself here. Another admin can, or it's done on the host: zonewiki user remove %s."
)

// A group's name that is taken (GroupTakenMsg).
const (
	msgGroupNameTaken message = "There is a group called %s already. Choose another name."
)

// A name that can't be a user's (ReservedNameMsg, users.go): the visitors'
// name, or one a task's assignee means otherwise.
const (
	msgUserNameVisitor  message = "\"%s\" can't be a user name: a public wiki's visitors change pages as \"%s\", and a user's changes would look like theirs. Choose another."
	msgUserNameReserved message = "\"%s\" can't be a user name: for a task's assignee, \"me\" means whoever is signed in and \"none\" no one. Choose another."
	msgUserNameKept     message = "\"%s\" can't be a user name: in a space's member list everyone means every user and admins the admins. Choose another."
)
