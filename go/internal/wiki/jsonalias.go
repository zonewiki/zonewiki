// JSONObj, the wiki's name for package jsonobj's Obj.

package wiki

import "zonewiki/internal/jsonobj"

// JSONObj is a JSON object read a member at a time (package jsonobj): a
// task request, an MCP message or a tool's arguments, a task file's task.
// The packages above the wiki name the type as jsonobj.Obj; the wiki's
// exported functions take it under this name.
type JSONObj = jsonobj.Obj
