// Messages of the spaces' files (spacefile.go, spaceentries.go), in the
// order of their calls.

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

// Making a user or a group whose name a space's list may already hold
// (saveConfig: entriesStuck), or onto a settings file whose users and
// groups aren't known.
const (
	msgEntriesFileStuck message = "%s may be named already in %s, which can't be changed (%s): mend that file by hand, or remove it, then try again."
	msgEntriesNotNow    message = "This can't be done now: a space's member list has to be mended by an admin first. Try again later."
	msgSettingsUnknown  message = "The settings file has an error (%s), so which users and groups there are isn't known, nor which entries of the spaces' member lists a change has to take out: mend it by hand first (zonewiki config check), then try again."
)
