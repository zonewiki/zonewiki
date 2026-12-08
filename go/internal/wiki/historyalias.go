// The history's types, package history's, under the wiki's names.

package wiki

import "zonewiki/internal/history"

type (
	// ChangeFacts: what git says of a page for its view, package history's.
	ChangeFacts = history.ChangeFacts
	// ChangeItem: a page or task a row of Changes names, package history's.
	ChangeItem = history.ChangeItem
	// ChangedTasks: the tasks the listed commits changed, package history's.
	ChangedTasks = history.ChangedTasks
	// ChangesOf: whose changes a list of them takes, package history's.
	ChangesOf = history.ChangesOf
	// CommitMark: whether an assistant wrote a commit, which, and where its
	// text is from, package history's.
	CommitMark = history.CommitMark
	// FileChange: a file a commit changed and how, package history's.
	FileChange = history.FileChange
	// GitEntry: a commit of a page's log, package history's.
	GitEntry = history.GitEntry
	// GrepHit: a line grep found in a page, package history's.
	GrepHit = history.GrepHit
	// LogEntry: a commit of the wiki's log, package history's; the files
	// its reader doesn't see are the wiki's alone (HiddenChanges).
	LogEntry = history.LogEntry
	// LogRecord: one record of git's log as read, package history's.
	LogRecord = history.LogRecord
	// UncommittedFile: a file git has changes of not yet committed, package
	// history's.
	UncommittedFile = history.UncommittedFile
	// UndoOffer: what a row of Changes offers to undo, package history's.
	UndoOffer = history.UndoOffer
)
