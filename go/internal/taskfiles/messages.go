// Messages of the task files: a task moved back while its earlier move
// across stores isn't finished, or to where another has its id, a list's delete made in part: a part of the
// catalog
// (go/guards/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgMoveUnfinished: a task moved back into the file its earlier move
// took it from, whose old copy the next start takes away
// (ErrMoveUnfinished): nothing was written.
const msgMoveUnfinished said.Message = "Nothing was written: this task's earlier move out of that space isn't finished yet. Zonewiki finishes it when it next starts; move the task there after that."

// msgIDTaken: a task moved, alone, with others or with its list, to an owner
// who has another task of its id (ErrIDTaken): said to who writes there, so
// sees that owner's tasks; nothing was written.
const msgIDTaken said.Message = "Nothing was written: there is another task with the same id where this one would go, and only one of the two could be kept there. Delete one of them, or leave them apart."

// msgListStays: a list deleted into another store whose tasks are there
// while its registry's part failed (ErrListStays): deleted again, it would
// be refused until that is done, and a task added to it would be left on no
// list then.
const msgListStays said.Message = "Its tasks are in the list they go to, but the list itself is still there: Zonewiki takes it away when it next starts (or an admin does, where the lists changed meanwhile). Don't delete it again or add tasks to it."

// msgListPartly: a list's delete across stores of which a part landed and
// the one its tasks go in, or one after it, didn't (ErrListPartly): deleted
// again, it is refused until the start, or an admin, settled that.
const msgListPartly said.Message = "The list isn't deleted yet: only a part of the change is made. Zonewiki finishes it when it next starts (or an admin does, where something changed meanwhile). Don't delete the list again or add tasks to it."

// msgListGone: a list's delete across stores whose registry landed and a
// later part didn't (ErrListGone): there is no list to delete again.
const msgListGone said.Message = "The list is gone, but a part of the change isn't made yet: Zonewiki finishes it when it next starts (or an admin does, where something changed meanwhile)."
