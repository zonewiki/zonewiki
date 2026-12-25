// Messages of people the web says: a group of groups (groupsweb.go) and
// the admin's users page (admin.go), in the order of their calls.

package wiki

// Making a group of groups (groupIncludesRoute).
const (
	MsgGroupExists message = "There is a group %s already. What it includes is under its Manage…."
)

// Disabling a user (userDisableRoute, admin.go).
const (
	MsgAdminNoDisablingSelf message = "not changed: you can't disable yourself here. Another admin can."
)

// Removing a user (userRemoveRoute, admin.go; zonewiki user remove).
const (
	MsgAdminNoRemovingSelf message = "not changed: you can't remove yourself here. Another admin can, or it's done on the host: zonewiki user remove %s."
	msgRemovalNotNoted     message = "%s couldn't be noted as removed in %s/removed-users, so isn't removed: %s"
	msgRemovalGrantsLeft   message = "%s isn't removed, as their assistants' connections (%s/grants) can't be read or ended: %s"
	msgRemovalLinkLeft     message = "%s isn't removed, as their open invite or reset link (%s/links) can't be read or ended: %s"
	// What has ended where the removal then fails, after why it did.
	msgRemovalEndedGrants message = " (already ended: their assistants' connections)"
	msgRemovalEndedLink   message = " (already ended: their open link)"
	msgRemovalEndedBoth   message = " (already ended: their open link and their assistants' connections)"
)
