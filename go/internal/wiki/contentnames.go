// Content's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. Content (pages and tasks) is
// package content (go/internal/content), which Wiki embeds, the tasks
// package tasks (go/internal/tasks) and what both rest on package shared
// (go/internal/shared), both of which Content embeds; their methods come
// by promotion. The wiki's own code names the three packages. Each name here is
// used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import (
	"zonewiki/internal/content"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasks"
)

// Content's types (package content).
type (
	// APITask: package content's APITask.
	APITask = tasks.APITask
	// AskError: package shared's AskError.
	AskError = shared.AskError
	// AssignedBefore: package content's AssignedBefore.
	AssignedBefore = tasks.AssignedBefore
	// DeletedPageShown: package content's DeletedPageShown.
	DeletedPageShown = content.DeletedPageShown
	// EditorSave: package content's EditorSave.
	EditorSave = content.EditorSave
	// Handed: package shared's Handed.
	Handed = shared.Handed
	// HelpDoc: package shared's HelpDoc.
	HelpDoc = shared.HelpDoc
	// Look: package content's Look.
	Look = tasks.Look
	// MergeOutcome: package content's MergeOutcome.
	MergeOutcome = content.MergeOutcome
	// PageMention: package shared's PageMention.
	PageMention = shared.PageMention
	// PageNewText: package content's PageNewText.
	PageNewText = content.PageNewText
	// Recurrence: package content's Recurrence.
	Recurrence = tasks.Recurrence
	// Req: package shared's Req.
	Req = shared.Req
	// SeenAt: package shared's SeenAt.
	SeenAt = shared.SeenAt
	// UploadSeen: package shared's UploadSeen.
	UploadSeen = shared.UploadSeen
	// UploadTicket: package shared's UploadTicket.
	UploadTicket = shared.UploadTicket
	// Watched: package shared's Watched.
	Watched = shared.Watched
)

// Content's constants (package content).
const (
	// MaxSameName: package content's MaxSameName.
	MaxSameName = content.MaxSameName
	// TicketLifetime: package shared's TicketLifetime.
	TicketLifetime = shared.TicketLifetime
	// TicketPrefix: package shared's TicketPrefix.
	TicketPrefix = shared.TicketPrefix
	// TicketsPerUser: package shared's TicketsPerUser.
	TicketsPerUser = shared.TicketsPerUser
	// UndoMost: package content's UndoMost.
	UndoMost = content.UndoMost
)

// Content's functions and variables (package content).
var (
	// AppendHeading: package content's AppendHeading.
	AppendHeading = content.AppendHeading
	// ConfirmValue: package shared's ConfirmValue.
	ConfirmValue = shared.ConfirmValue
	// ConfirmedDigest: package shared's ConfirmedDigest.
	ConfirmedDigest = shared.ConfirmedDigest
	// ConflictBlocks: package content's ConflictBlocks.
	ConflictBlocks = content.ConflictBlocks
	// DocsRoot: package shared's DocsRoot.
	DocsRoot = shared.DocsRoot
	// ErrNotYourComment: package content's ErrNotYourComment.
	ErrNotYourComment = tasks.ErrNotYourComment
	// FindPublic: package shared's FindPublic.
	FindPublic = shared.FindPublic
	// FolderKey: package shared's FolderKey.
	FolderKey = shared.FolderKey
	// HelpNameRE: package shared's HelpNameRE.
	HelpNameRE = shared.HelpNameRE
	// InFolder: package shared's InFolder.
	InFolder = shared.InFolder
	// IsNoPage: package content's IsNoPage.
	IsNoPage = content.IsNoPage
	// ListFollowKey: package shared's ListFollowKey.
	ListFollowKey = shared.ListFollowKey
	// ManualPages: package shared's ManualPages.
	ManualPages = shared.ManualPages
	// ManualTopics: package shared's ManualTopics.
	ManualTopics = shared.ManualTopics
	// MdLinkMisses: package content's MdLinkMisses.
	MdLinkMisses = content.MdLinkMisses
	// ModTime: package shared's ModTime.
	ModTime = shared.ModTime
	// NoteDate: package content's NoteDate.
	NoteDate = content.NoteDate
	// Partly: package content's Partly.
	Partly = content.Partly
	// PendingNote: package content's PendingNote.
	PendingNote = content.PendingNote
	// PendingPagesNote: package content's PendingPagesNote.
	PendingPagesNote = content.PendingPagesNote
	// PublicFiles: package shared's PublicFiles.
	PublicFiles = shared.PublicFiles
	// PublicStamp: package shared's PublicStamp.
	PublicStamp = shared.PublicStamp
	// ReadDoc: package shared's ReadDoc.
	ReadDoc = shared.ReadDoc
	// SplitConfirm: package shared's SplitConfirm.
	SplitConfirm = shared.SplitConfirm
	// UploadedMeanwhile: package content's UploadedMeanwhile.
	UploadedMeanwhile = content.UploadedMeanwhile
)
