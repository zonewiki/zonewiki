// Messages of the pages' files (pages.go): page names and titles a person
// may type, folders a page can't go in, a moved page not written: a part
// of the catalog (go/guards/messages_guard_test.go).

package pagefiles

import (
	"zonewiki/internal/said"
)

const (
	msgPageHiddenFolder       said.Message = "“%s”: pages can't go in folders starting with '_' or '.'"
	msgPageHiddenFolderQuoted said.Message = "%q: pages can't go in folders starting with '_' or '.'"
)

// msgAcrossStores: a change whose files lie in two spaces kept apart
// (storage.ErrAcrossStores, AcrossStores): nothing was written.
const msgAcrossStores said.Message = "This change reaches two spaces, which are kept apart: nothing was written."

// msgSpaceErasing: a change in a space that is being deleted for good
// (storage.ErrSpaceErasing, SpaceErasing): nothing was written.
const msgSpaceErasing said.Message = "A space this change writes in is being deleted for good: nothing was written."

// msgStoreAway: a change in a space whose store isn't made yet or is
// closed (storage.ErrStoreAway, StoreAway): nothing was written.
const msgStoreAway said.Message = "Nothing was written: a space this change writes in can't be written to right now. Ask whoever runs this wiki to look at Zonewiki's log, which says why."

// msgSequenceUnread: any change while the record of an unfinished one
// can't be read (storage.ErrSequenceUnread, SequenceUnread): nothing was
// written, and no start finishes it.
const msgSequenceUnread said.Message = "Nothing was written: the record of an unfinished change can't be read, so Zonewiki can't tell what it holds back. An admin must look at it (the Admin page and the log say more); trying again won't help until then."

// A page's name or title a person may have typed (NameRefused, TitleRefused).
const (
	msgPageNameDevice said.Message = "A page or folder can't be named %q: Windows reads that as a device's name, so the wiki's files couldn't be copied there. Pick another name."
	msgPageNameColon  said.Message = "A page or folder can't have a ':' in its name (%q): Windows can't store such a file. Pick another name."
	// msgPageNameTilde: a "~" outside the users' folder, as their folders
	// were spelled before it (spaces/~alice/x): of the name alone, the
	// same whoever asks and whatever lies there; %s is UserFolder's.
	msgPageNameTilde  said.Message = `A page or folder can't have a "~" in its name (%q): only the folder of the personal spaces is called so, and a personal space's pages are in %s/.`
	msgPageTitleLines said.Message = "A page's title is one line"
)
