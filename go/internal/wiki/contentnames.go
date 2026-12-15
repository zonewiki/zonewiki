// Content's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. Content (pages and tasks) is
// package content (go/internal/content), which Wiki embeds, the pages
// package pages (go/internal/pages), the tasks package tasks
// (go/internal/tasks) and what both rest on package shared
// (go/internal/shared), all of which Content embeds; their methods come
// by promotion. The wiki's own code names the four packages. Each name here is
// used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import (
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasks"
)

// Content's types (packages pages, tasks, shared).
type (
	// APITask: package tasks' APITask.
	APITask = tasks.APITask
	// AskError: package shared's AskError.
	AskError = shared.AskError
	// AssignedBefore: package tasks' AssignedBefore.
	AssignedBefore = tasks.AssignedBefore
	// DeletedPageShown: package pages' DeletedPageShown.
	DeletedPageShown = pages.DeletedPageShown
	// EditorSave: package pages' EditorSave.
	EditorSave = pages.EditorSave
	// Handed: package shared's Handed.
	Handed = shared.Handed
	// HelpDoc: package shared's HelpDoc.
	HelpDoc = shared.HelpDoc
	// Look: package tasks' Look.
	Look = tasks.Look
	// MergeOutcome: package pages' MergeOutcome.
	MergeOutcome = pages.MergeOutcome
	// PageMention: package shared's PageMention.
	PageMention = shared.PageMention
	// PageNewText: package pages' PageNewText.
	PageNewText = pages.PageNewText
	// Recurrence: package tasks' Recurrence.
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

// Content's constants (packages pages, tasks, shared).
const (
	// MaxSameName: package pages' MaxSameName.
	MaxSameName = pages.MaxSameName
	// TicketLifetime: package shared's TicketLifetime.
	TicketLifetime = shared.TicketLifetime
	// TicketPrefix: package shared's TicketPrefix.
	TicketPrefix = shared.TicketPrefix
	// TicketsPerUser: package shared's TicketsPerUser.
	TicketsPerUser = shared.TicketsPerUser
	// UndoMost: package pages' UndoMost.
	UndoMost = pages.UndoMost
)

// Content's functions and variables (packages pages, tasks, shared).
var (
	// AppendHeading: package pages' AppendHeading.
	AppendHeading = pages.AppendHeading
	// ConfirmValue: package shared's ConfirmValue.
	ConfirmValue = shared.ConfirmValue
	// ConfirmedDigest: package shared's ConfirmedDigest.
	ConfirmedDigest = shared.ConfirmedDigest
	// ConflictBlocks: package pages' ConflictBlocks.
	ConflictBlocks = pages.ConflictBlocks
	// DocsRoot: package shared's DocsRoot.
	DocsRoot = shared.DocsRoot
	// ErrNotYourComment: package tasks' ErrNotYourComment.
	ErrNotYourComment = tasks.ErrNotYourComment
	// FindPublic: package shared's FindPublic.
	FindPublic = shared.FindPublic
	// FolderKey: package shared's FolderKey.
	FolderKey = shared.FolderKey
	// HelpNameRE: package shared's HelpNameRE.
	HelpNameRE = shared.HelpNameRE
	// InFolder: package shared's InFolder.
	InFolder = shared.InFolder
	// IsNoPage: package pages' IsNoPage.
	IsNoPage = pages.IsNoPage
	// ListFollowKey: package shared's ListFollowKey.
	ListFollowKey = shared.ListFollowKey
	// ManualPages: package shared's ManualPages.
	ManualPages = shared.ManualPages
	// ManualTopics: package shared's ManualTopics.
	ManualTopics = shared.ManualTopics
	// MdLinkMisses: package pages' MdLinkMisses.
	MdLinkMisses = pages.MdLinkMisses
	// ModTime: package shared's ModTime.
	ModTime = shared.ModTime
	// NoteDate: package pages' NoteDate.
	NoteDate = pages.NoteDate
	// Partly: package pages' Partly.
	Partly = pages.Partly
	// PendingNote: package pages' PendingNote.
	PendingNote = pages.PendingNote
	// PendingPagesNote: package pages' PendingPagesNote.
	PendingPagesNote = pages.PendingPagesNote
	// PublicFiles: package shared's PublicFiles.
	PublicFiles = shared.PublicFiles
	// PublicStamp: package shared's PublicStamp.
	PublicStamp = shared.PublicStamp
	// ReadDoc: package shared's ReadDoc.
	ReadDoc = shared.ReadDoc
	// SplitConfirm: package shared's SplitConfirm.
	SplitConfirm = shared.SplitConfirm
	// UploadedMeanwhile: package pages' UploadedMeanwhile.
	UploadedMeanwhile = pages.UploadedMeanwhile
)
