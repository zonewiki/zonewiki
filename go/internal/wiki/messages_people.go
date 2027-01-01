// Messages of people the web says: the admin's users page (admin.go), in
// the order of their calls.

package wiki

// Disabling a user (userDisableRoute, admin.go).
const (
	MsgAdminNoDisablingSelf message = "not changed: you can't disable yourself here. Another admin can."
)

// Removing a user (userRemoveRoute, admin.go; zonewiki user remove).
const (
	MsgAdminNoRemovingSelf  message = "not changed: you can't remove yourself here. Another admin can, or it's done on the host: zonewiki user remove %s."
	msgRemovalNotNoted      message = "%s couldn't be noted as removed in %s/removed-users, so isn't removed: %s"
	msgRemovalGrantsLeft    message = "%s isn't removed, as their assistants' connections (%s/grants) can't be read or ended: %s"
	msgRemovalLinkLeft      message = "%s isn't removed, as their open invite or reset link (%s/links) can't be read or ended: %s"
	msgRemovalProposalsLeft message = "%s isn't removed, as the changes of guides their assistants proposed (%s/guide-proposals) can't all be deleted: %s"
	msgRemovalSharesLeft    message = "%s isn't removed, as the share links they made (%s/share-links) can't be read or ended: %s"
	// What has ended where the removal then fails, after why it did, and
	// what may have.
	msgRemovalEnded          message = " (already ended: %s)"
	msgRemovalEndedLink      message = "their open link"
	msgRemovalEndedGrants    message = "their assistants' connections"
	msgRemovalEndedProposals message = "the changes of guides they proposed"
	msgRemovalEndedShares    message = "the share links they made"
)
