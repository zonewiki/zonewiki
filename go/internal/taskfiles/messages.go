// Messages of the task files: a task moved back while its earlier move
// across stores isn't finished: a part of the catalog
// (go/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgMoveUnfinished: a task moved back into the file its earlier move
// took it from, whose old copy the next start takes away
// (ErrMoveUnfinished): nothing was written.
const msgMoveUnfinished said.Message = "Nothing was written: this task's earlier move out of that space isn't finished yet. Zonewiki finishes it when it next starts; move the task there after that."

// msgMoveUnreadable: a write refused while the record of a move across
// spaces can't be read (ErrMoveUnreadable): which old copies it hides
// can't be told, and a write would keep or lose one.
const msgMoveUnreadable said.Message = "Nothing was written: the record of a task move across spaces can't be read, so Zonewiki can't tell which copy of a moved task is the current one. An admin must look at it (the log names it); trying again won't help until then."
