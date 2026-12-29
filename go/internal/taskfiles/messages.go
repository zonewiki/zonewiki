// Messages of the task files: a task moved to where another has its id, a
// move or a list's delete made in part: a part of the
// catalog
// (go/guards/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgIDTaken: a task moved, alone, with others or with its list, to an owner
// who has another task of its id (ErrIDTaken): said to who writes there, so
// sees that owner's tasks; nothing was written.
const msgIDTaken said.Message = "Nothing was written: there is another task with the same id where this one would go, and only one of the two could be kept there. Delete one of them, or leave them apart."

// msgInBoth: a task's move across stores that stopped after its first part
// (ErrInBoth). It names no place: who reads it may see one of them alone.
const msgInBoth said.Message = "The change is made only in part: a task may now be in both its old and its new place. Compare the two, then delete the one you don't want."

// msgListPartly: a list's delete across stores that stopped before the list
// was taken away (ErrListPartly).
const msgListPartly said.Message = "The list isn't deleted: only a part of the change is made. Its tasks may now be in both lists: compare the two, then delete those you don't want."

// msgListGone: a list's delete across stores whose registry landed and a
// later part didn't (ErrListGone): there is no list to delete again.
const msgListGone said.Message = "The list is gone, but a part of the change isn't made: some tasks may now be in both their old and their new place. Compare the two, then delete those you don't want."
