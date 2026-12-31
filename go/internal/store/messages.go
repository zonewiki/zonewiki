// Messages of the store (storage.go): a wiki with no room left: a part of
// the catalog (go/guards/messages_guard_test.go).

package store

import (
	"zonewiki/internal/said"
)

// Room in the wiki (CheckRoom).
const (
	msgStorageFull said.Message = "The wiki is full: %s of %s used. Delete pages or files to make room."
	// msgStorageUntold: storage-max is set, and the wiki's size can't be
	// told (a folder the server can't read): nothing is added.
	msgStorageUntold said.Message = "The wiki's size can't be told, so nothing more is added (it may hold up to %s). The server's log names the folder it can't read."
)

// msgSequenceNoHistory: a change across two spaces kept apart, one of
// which keeps no history, which such a change needs
// (SequenceHistoryRefused): nothing was written.
const msgSequenceNoHistory said.Message = "This change reaches two spaces kept apart, and one of them keeps no history, which such a change needs: nothing was written."

// msgSequenceIgnored: a change across two spaces kept apart that would put
// a file git ignores (ignoredRefused), so that no version would hold it:
// nothing was written.
const msgSequenceIgnored said.Message = "This change reaches two spaces kept apart, and a .gitignore in one of them names a file it would write there, so no version of that file would be kept: nothing was written."

// msgMarked: a change that would take away, or restore over, a file git was
// told not to look at (MarkedError): nothing was written.
const msgMarked said.Message = "Nothing was changed: git was told not to look at a file this change would take away or restore over, so no version would hold what is lost."

// msgUntracked: a change that would go over a file git holds nothing of
// (MarkedError, Untracked), whose text its user may not have seen: nothing was
// written.
const msgUntracked said.Message = "Nothing was changed: git keeps nothing of a file this change would write over, so no version would hold what is lost."

// msgSequenceFolder: a change across two spaces kept apart that would put or
// take away a file in a folder Zonewiki can't write in (FolderError):
// nothing was written.
const msgSequenceFolder said.Message = "This change reaches two spaces kept apart, and Zonewiki can't write in a folder of one of them: nothing was written."

// MsgSequenceNoStore: a change across stores reaching a place that is in
// none of the wiki's stores (SequenceHistoryRefused, and a move's own
// checks: pages' historyAcrossRefused): nothing was written.
const MsgSequenceNoStore said.Message = "This change reaches a place that none of the wiki's spaces keeps: nothing was written."

// MsgCloneNotNow: what a clone of a space's history is told, to one who
// is in the space, where its repository can't be served now
// (ErrCloneRefused: HEAD on no branch with a commit, borrowed objects,
// git failing before its first byte): the /git/ door's CloneRefused words.
//
//zone:door
const MsgCloneNotNow said.Message = "this space's history can't be cloned now"

// MsgCloneNotServed: what a fetch or clone is told, to one who clones the
// space, whose request asks what isn't served (ErrCloneNotServed: git's
// --shallow-exclude above all, the one such request git's client makes):
// the /git/ door's ClonePackRefused words.
//
//zone:door
const MsgCloneNotServed said.Message = "a space's history is cloned without --shallow-exclude: this request asks for what isn't served"
