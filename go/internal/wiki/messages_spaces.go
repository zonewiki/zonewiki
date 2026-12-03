// Messages of the spaces' files (spacefile.go), in the order of their
// calls.

package wiki

// Writing a space's member list or title (SetSpaceMembers, SetSpaceTitle,
// changeSpaceFile).
const (
	msgSpaceName         message = "\"%s\" can't be a space's name: %s, and not private, main, everyone or admins."
	msgSpaceEntryBad     message = "\"%s\" isn't an entry of a member list: a user's name, @group, everyone or admins, with :writes or :owns (everyone never owns)."
	msgSpaceReadsNotKept message = "%s can't be given reads: a member list's entries write or own for now."
	msgSpaceEntryTwice   message = "%s is in the list twice: give each one entry, with the role it should have."
	msgSpaceTitleBad     message = "A space's title is one line of at most 200 characters."
	msgSpaceFileBroken   message = "%s can't be read (%s): fix it by hand first, so that nothing it says is lost."
)
