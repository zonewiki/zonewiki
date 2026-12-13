// Content's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. Content (pages and tasks) is
// package content (go/internal/content), which Wiki embeds; its methods come
// by promotion. The wiki's own code names package content. Each name here is
// used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import "zonewiki/internal/content"

// Content's types (package content).
type (
	// APITask: package content's APITask.
	APITask = content.APITask
	// AskError: package content's AskError.
	AskError = content.AskError
	// AssignedBefore: package content's AssignedBefore.
	AssignedBefore = content.AssignedBefore
	// DeletedPageShown: package content's DeletedPageShown.
	DeletedPageShown = content.DeletedPageShown
	// EditorSave: package content's EditorSave.
	EditorSave = content.EditorSave
	// Handed: package content's Handed.
	Handed = content.Handed
	// HelpDoc: package content's HelpDoc.
	HelpDoc = content.HelpDoc
	// Look: package content's Look.
	Look = content.Look
	// MergeOutcome: package content's MergeOutcome.
	MergeOutcome = content.MergeOutcome
	// PageMention: package content's PageMention.
	PageMention = content.PageMention
	// PageNewText: package content's PageNewText.
	PageNewText = content.PageNewText
	// Recurrence: package content's Recurrence.
	Recurrence = content.Recurrence
	// Req: package content's Req.
	Req = content.Req
	// SeenAt: package content's SeenAt.
	SeenAt = content.SeenAt
	// UploadSeen: package content's UploadSeen.
	UploadSeen = content.UploadSeen
	// UploadTicket: package content's UploadTicket.
	UploadTicket = content.UploadTicket
	// Watched: package content's Watched.
	Watched = content.Watched
)

// Content's constants (package content).
const (
	// MaxSameName: package content's MaxSameName.
	MaxSameName = content.MaxSameName
	// TicketLifetime: package content's TicketLifetime.
	TicketLifetime = content.TicketLifetime
	// TicketPrefix: package content's TicketPrefix.
	TicketPrefix = content.TicketPrefix
	// TicketsPerUser: package content's TicketsPerUser.
	TicketsPerUser = content.TicketsPerUser
	// UndoMost: package content's UndoMost.
	UndoMost = content.UndoMost
)

// Content's functions and variables (package content).
var (
	// AppendHeading: package content's AppendHeading.
	AppendHeading = content.AppendHeading
	// ConfirmValue: package content's ConfirmValue.
	ConfirmValue = content.ConfirmValue
	// ConfirmedDigest: package content's ConfirmedDigest.
	ConfirmedDigest = content.ConfirmedDigest
	// ConflictBlocks: package content's ConflictBlocks.
	ConflictBlocks = content.ConflictBlocks
	// DocsRoot: package content's DocsRoot.
	DocsRoot = content.DocsRoot
	// ErrNotYourComment: package content's ErrNotYourComment.
	ErrNotYourComment = content.ErrNotYourComment
	// FindPublic: package content's FindPublic.
	FindPublic = content.FindPublic
	// FolderKey: package content's FolderKey.
	FolderKey = content.FolderKey
	// HelpNameRE: package content's HelpNameRE.
	HelpNameRE = content.HelpNameRE
	// InFolder: package content's InFolder.
	InFolder = content.InFolder
	// IsNoPage: package content's IsNoPage.
	IsNoPage = content.IsNoPage
	// ListFollowKey: package content's ListFollowKey.
	ListFollowKey = content.ListFollowKey
	// ManualPages: package content's ManualPages.
	ManualPages = content.ManualPages
	// ManualTopics: package content's ManualTopics.
	ManualTopics = content.ManualTopics
	// MdLinkMisses: package content's MdLinkMisses.
	MdLinkMisses = content.MdLinkMisses
	// ModTime: package content's ModTime.
	ModTime = content.ModTime
	// NoteDate: package content's NoteDate.
	NoteDate = content.NoteDate
	// Partly: package content's Partly.
	Partly = content.Partly
	// PendingNote: package content's PendingNote.
	PendingNote = content.PendingNote
	// PendingPagesNote: package content's PendingPagesNote.
	PendingPagesNote = content.PendingPagesNote
	// PublicFiles: package content's PublicFiles.
	PublicFiles = content.PublicFiles
	// PublicStamp: package content's PublicStamp.
	PublicStamp = content.PublicStamp
	// ReadDoc: package content's ReadDoc.
	ReadDoc = content.ReadDoc
	// SplitConfirm: package content's SplitConfirm.
	SplitConfirm = content.SplitConfirm
	// UploadedMeanwhile: package content's UploadedMeanwhile.
	UploadedMeanwhile = content.UploadedMeanwhile
)
