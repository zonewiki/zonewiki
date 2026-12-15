// Content's names the packages above the wiki read through it: the web,
// the tools (mcp) and main name them wiki.X. Content (pages and tasks) is
// package content (go/internal/content), which Wiki embeds, and what
// pages and tasks rest on package shared (go/internal/shared), which
// Content embeds; their methods come by promotion. The pages (package
// pages) and the tasks (package tasks) are Wiki's named fields Pages and
// Tasks, and the doors name their packages' types and functions as
// pages.X and tasks.X. The wiki's own code names the four packages. Each
// name here is used above the wiki (TestTheWikisForwardedNamesAreUsedAbove).

package wiki

import (
	"zonewiki/internal/shared"
)

// Content's types (package shared).
type (
	// AskError: package shared's AskError.
	AskError = shared.AskError
	// Handed: package shared's Handed.
	Handed = shared.Handed
	// HelpDoc: package shared's HelpDoc.
	HelpDoc = shared.HelpDoc
	// PageMention: package shared's PageMention.
	PageMention = shared.PageMention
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

// Content's constants (package shared).
const (
	// TicketLifetime: package shared's TicketLifetime.
	TicketLifetime = shared.TicketLifetime
	// TicketPrefix: package shared's TicketPrefix.
	TicketPrefix = shared.TicketPrefix
	// TicketsPerUser: package shared's TicketsPerUser.
	TicketsPerUser = shared.TicketsPerUser
)

// Content's functions and variables (package shared).
var (
	// ConfirmValue: package shared's ConfirmValue.
	ConfirmValue = shared.ConfirmValue
	// ConfirmedDigest: package shared's ConfirmedDigest.
	ConfirmedDigest = shared.ConfirmedDigest
	// DocsRoot: package shared's DocsRoot.
	DocsRoot = shared.DocsRoot
	// FindPublic: package shared's FindPublic.
	FindPublic = shared.FindPublic
	// FolderKey: package shared's FolderKey.
	FolderKey = shared.FolderKey
	// HelpNameRE: package shared's HelpNameRE.
	HelpNameRE = shared.HelpNameRE
	// InFolder: package shared's InFolder.
	InFolder = shared.InFolder
	// ListFollowKey: package shared's ListFollowKey.
	ListFollowKey = shared.ListFollowKey
	// ManualPages: package shared's ManualPages.
	ManualPages = shared.ManualPages
	// ManualTopics: package shared's ManualTopics.
	ManualTopics = shared.ManualTopics
	// ModTime: package shared's ModTime.
	ModTime = shared.ModTime
	// PublicFiles: package shared's PublicFiles.
	PublicFiles = shared.PublicFiles
	// PublicStamp: package shared's PublicStamp.
	PublicStamp = shared.PublicStamp
	// ReadDoc: package shared's ReadDoc.
	ReadDoc = shared.ReadDoc
	// SplitConfirm: package shared's SplitConfirm.
	SplitConfirm = shared.SplitConfirm
)
