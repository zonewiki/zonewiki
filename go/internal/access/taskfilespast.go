// A task's files in the history: what the history holds under a space's
// _tasks/files/<id>/ is that space's past (seesTaskFilesPast). Moving and
// mending the files on disk is taskfilesmend.go's.

package access

import (
	"zonewiki/internal/place"
)

// seesTaskFilesPast: user may read what the history holds of the task
// id's files, in the folder of the place p (HistoryPlaceOf), every version
// of them: who is in that space, whether or not they see the task now (one
// that moved away, one deleted for good), and no one else, the task's
// readers elsewhere neither: only that space's tasks' files are ever
// committed there (a new task's dialog's wait in its uploader's own space,
// taskFilesOwner). Only who has an account (hasAccount): never a
// visitor, who sees no task, nor a name with none. The path and the
// commit (seesPathIn's rel and at) don't change the answer.
func (ac *Access) seesTaskFilesPast(user Asker, _, id string, p place.Place, _ string) bool {
	if !place.TaskFolderRE.MatchString(id) || !ac.hasAccount(user) {
		return false
	}
	return ac.Sees(p, user)
}
