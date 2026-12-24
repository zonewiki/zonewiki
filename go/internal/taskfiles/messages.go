// Messages of the task files: a task moved back while its earlier move
// across stores isn't finished, a list's delete made in part: a part of the
// catalog
// (go/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgMoveUnfinished: a task moved back into the file its earlier move
// took it from, whose old copy the next start takes away
// (ErrMoveUnfinished): nothing was written.
const msgMoveUnfinished said.Message = "Nothing was written: this task's earlier move out of that space isn't finished yet. Zonewiki finishes it when it next starts; move the task there after that."

// msgListStays: a list deleted into another store whose tasks are there
// while its registry's part failed (errListStays): deleted again, it would
// be refused until that is done, and a task added to it would be left on no
// list then.
const msgListStays said.Message = "Its tasks are in the list they go to, but the list itself is still there: Zonewiki takes it away when it next starts (or an admin does, where the lists changed meanwhile). Don't delete it again or add tasks to it."

// msgListPartly: a list's delete across stores of which a part landed and
// the one its tasks go in, or one after it, didn't (errListPartly): deleted
// again, it is refused until the start, or an admin, settled that.
const msgListPartly said.Message = "The list isn't deleted yet: only a part of the change is made. Zonewiki finishes it when it next starts (or an admin does, where the lists changed meanwhile). Don't delete the list again or add tasks to it."
