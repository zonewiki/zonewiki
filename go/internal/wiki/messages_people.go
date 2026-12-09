// Messages of people: groups (groups.go), signing up (signup.go) and the
// admin's users page (admin.go), in the order of their calls.

package wiki

import "zonewiki/internal/access"

// A group's name and the groups a group includes (GroupsNamed, OneGroupName).
const (
	msgGroupNameKept = access.MsgGroupNameKept
)

// The people named for a group (UsersNamed, MakeGroupOp).
const (
	msgGroupNotUser = access.MsgGroupNotUser
)

// Changing who is in a group (GroupPeopleOp).
const (
	msgGroupKeepsOwner message = "A group keeps an owner: name who takes it over before you take yourself out."
)

// Renaming a group (RenameGroupOp).
const (
	msgGroupAlreadyCalled message = "The group is called %s already."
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
