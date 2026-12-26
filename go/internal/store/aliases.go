// The people's and the history's types the store's files name, under the
// names they had in package wiki (peoplealias.go, historyalias.go there).

package store

import (
	"zonewiki/internal/history"
	"zonewiki/internal/people"
)

type (
	// Settings: the settings file as read, package people's.
	// Open to storetest for the settings a test's store runs on.
	//
	//zone:door storetest
	Settings = people.Settings
	// User: a user of the settings, package people's.
	User = people.User
	// CommitMark: whether an assistant wrote a commit, which, and where its
	// text is from, package history's.
	CommitMark = history.CommitMark
	// FileChange: a file a commit changed and how, package history's.
	FileChange = history.FileChange
	// GitEntry: a commit of a page's log, package history's.
	GitEntry = history.GitEntry
	// LogEntry: a commit of the wiki's log, package history's.
	LogEntry = history.LogEntry
	// UncommittedFile: a file git has changes of not yet committed, package
	// history's.
	UncommittedFile = history.UncommittedFile
)
