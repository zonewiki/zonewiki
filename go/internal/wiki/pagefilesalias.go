// A page's files, package pagefiles's types, under the wiki's names.

package wiki

import "zonewiki/internal/pagefiles"

type (
	// FolderAsk: what ListFolder is asked for, package pagefiles's.
	FolderAsk = pagefiles.FolderAsk
	// FolderChoice: a folder as a field suggests it, package pagefiles's.
	FolderChoice = pagefiles.FolderChoice
	// FolderList: a folder as its asker finds it, package pagefiles's.
	FolderList = pagefiles.FolderList
	// FolderPage: a listed page, package pagefiles's.
	FolderPage = pagefiles.FolderPage
	// PageFile: a page's file and slug, package pagefiles's.
	PageFile = pagefiles.PageFile
	// PageRef: a page as {slug, title}, package pagefiles's.
	PageRef = pagefiles.PageRef
	// Quicknote: a note in the list, package pagefiles's.
	Quicknote = pagefiles.Quicknote
	// RequestFacts: what the views ask of a Req's request, package pagefiles's.
	RequestFacts = pagefiles.RequestFacts
	// Subfolder: a folder in a listed one, package pagefiles's.
	Subfolder = pagefiles.Subfolder
	// WriteError: a write that failed part way, package pagefiles's.
	WriteError = pagefiles.WriteError
)
