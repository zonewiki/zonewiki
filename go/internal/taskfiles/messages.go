// Messages of the task files: a task moved back while its earlier move
// across stores isn't finished: a part of the catalog
// (go/messages_guard_test.go).

package taskfiles

import "zonewiki/internal/said"

// msgMoveUnfinished: a task moved back into the file its earlier move
// took it from, whose old copy the next start takes away
// (errMoveUnfinished): nothing was written.
const msgMoveUnfinished said.Message = "Nothing was written: this task's earlier move out of that space isn't finished yet. Zonewiki finishes it when it next starts; move the task there after that."
