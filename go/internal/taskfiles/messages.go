// Messages of the task files: a task moved to where another has its id, a
// change, a move or a list's delete made in part: a part of the catalog
// (go/guards/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgIDTaken: a task moved, alone, with others or with its list, to an owner
// who has another task of its id (ErrIDTaken): said to who writes there, so
// sees that owner's tasks; nothing was written.
const msgIDTaken said.Message = "Nothing was written: there is another task with the same id where this one would go, and only one of the two could be kept there. Delete one of them, or leave them apart."

// msgTasksChangedInPart: a change of several spaces' tasks that stopped after
// the first space's, with no task moved: each has one copy still
// (stoppedAnswer).
const msgTasksChangedInPart said.Message = "Saved only in part: the tasks of one space are changed, those of another may not be, as a write failed. Make the change again."

// The answer to a change across spaces that stopped with what it moves in both
// places (InBoth), by why it stopped: %s is what is in both, in its door's words.
// Not committed, a page is by saving it again as it is; a task saved
// unchanged writes nothing, so tasks and a list have ways of their own. A
// changed task takes its file along alone, a list renamed all of the list.
const (
	msgInBothUncommitted said.Message = "%s, as the new copy couldn't be committed. First save it again or commit it; only then delete the old one, or the text may be lost."
	msgTasksUncommitted  said.Message = "%s, as the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or change each task moved once more; only then delete the old one, or the text may be lost."
	msgListUncommitted   said.Message = "%s, as the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or rename the new list; only then delete the old one, or the text may be lost."
	msgInBothNewChanged  said.Message = "%s, as the new copy was changed meanwhile or can't be read. Compare the two, then delete the one you don't want."
	msgInBothOldChanged  said.Message = "%s, as the old copy was changed meanwhile. Compare the two, then delete the one you don't want."
	msgInBothFailed      said.Message = "%s, as a write failed. Compare the two, and delete the old one only once the new one is whole and committed."
)

// What is in both places, by the door (InBoth's lead): tasks moved
// (TasksInBoth), a list's delete that stopped before the list was taken away
// (ErrListPartly), and one that stopped after it (ErrListGone).
const (
	msgTasksInBoth said.Message = "Moved only in part: a task may be in both its old and its new place"
	msgListPartly  said.Message = "The list isn't deleted: its tasks may be in both lists"
	msgListGone    said.Message = "The list is gone, but some of its tasks may be in both their old and their new place"
)
