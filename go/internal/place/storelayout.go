// The old form of the functions of the paths, asked of a layout: each
// calls the function, or the method of Place, of its name.

package place

import (
	"regexp"
	"zonewiki/internal/taskmodel"
)

// StoreLayout: how a wiki's files are split among its stores.
type StoreLayout int

const (
	// SpaceStores: one store per space, a rel's first names say which:
	// "~", a user's name and a private space's name, or a made space's
	// name (or "main"), each followed by the rel inside it. The paths of
	// a wiki kept whole in one store too (SQLite's: KeptWholeOf).
	SpaceStores StoreLayout = iota
)

// Layout: the layout f resolves under.
func (f From) Layout() StoreLayout { return SpaceStores }

// AddressedFolder: the function AddressedFolder, asked of a layout.
func (StoreLayout) AddressedFolder(name string) (string, bool) { return AddressedFolder(name) }

// Folder: Place's method Folder, asked of a layout.
func (StoreLayout) Folder(p Place) (string, bool) { return p.Folder() }

// FolderNames: the function FolderNames, asked of a layout.
func (StoreLayout) FolderNames(file string) int { return FolderNames(file) }

// FolderOwner: the function FolderOwner, asked of a layout.
func (StoreLayout) FolderOwner(folder string) (taskmodel.Owner, bool) { return FolderOwner(folder) }

// FoldersWithin: the function FoldersWithin, asked of a layout.
func (StoreLayout) FoldersWithin(file string) []string { return FoldersWithin(file) }

// HiddenAs: the function HiddenAs, asked of a layout.
func (StoreLayout) HiddenAs(name string) string { return HiddenAs(name) }

// HideJudged: the function HideJudged, asked of a layout.
func (StoreLayout) HideJudged(msg string, words []JudgedWord, isStore func(key string) bool, urls []URLSpan) string {
	return HideJudged(msg, words, isStore, urls)
}

// HideOtherStores: the function HideOtherStores, asked of a layout.
func (StoreLayout) HideOtherStores(text, key string, files []string, names func(key string) bool) (string, []string) {
	return HideOtherStores(text, key, files, names)
}

// Home: Place's method Home, asked of a layout.
func (StoreLayout) Home(p Place) string { return p.Home() }

// InSpaceFolder: the function InSpaceFolder, asked of a layout.
func (StoreLayout) InSpaceFolder(p string) bool { return InSpaceFolder(p) }

// InUserFolder: the function InUserFolder, asked of a layout.
func (StoreLayout) InUserFolder(p string) bool { return InUserFolder(p) }

// LinkedFolder: Place's method LinkedFolder, asked of a layout.
func (StoreLayout) LinkedFolder(p Place) string { return p.LinkedFolder() }

// Lists: Place's method Lists, asked of a layout.
func (StoreLayout) Lists(p, q Place) bool { return p.Lists(q) }

// MainFolder: the function MainFolder, asked of a layout.
func (StoreLayout) MainFolder() string { return MainFolder() }

// MainHolds: the function MainHolds, asked of a layout.
func (StoreLayout) MainHolds(rel string) bool { return MainHolds(rel) }

// NamesKeptDir: the function NamesKeptDir, asked of a layout.
func (StoreLayout) NamesKeptDir(msg string) bool { return NamesKeptDir(msg) }

// OtherStoresWords: the function OtherStoresWords, asked of a layout.
func (StoreLayout) OtherStoresWords(text, key string) []StoreWord { return OtherStoresWords(text, key) }

// OwnWords: the function OwnWords, asked of a layout.
func (StoreLayout) OwnWords(text string, files []string) []JudgedWord { return OwnWords(text, files) }

// OwnerFolder: the function OwnerFolder, asked of a layout.
func (StoreLayout) OwnerFolder(owner taskmodel.Owner) string { return OwnerFolder(owner) }

// PrivateSpaceFolder: the function PrivateSpaceFolder, asked of a layout.
func (StoreLayout) PrivateSpaceFolder(user, space string) (string, bool) {
	return PrivateSpaceFolder(user, space)
}

// PrivateStoresFolder: the function PrivateStoresFolder, asked of a layout.
func (StoreLayout) PrivateStoresFolder(user string) (string, bool) { return PrivateStoresFolder(user) }

// PromotedSlug: the function PromotedSlug, asked of a layout.
func (StoreLayout) PromotedSlug(folder, name, date string) string {
	return PromotedSlug(folder, name, date)
}

// QuicknoteRE: the function QuicknoteRE, asked of a layout.
func (StoreLayout) QuicknoteRE() *regexp.Regexp { return QuicknoteRE() }

// Slug: the function Slug, asked of a layout.
func (StoreLayout) Slug(name string) string { return Slug(name) }

// SpaceAt: the function SpaceAt, asked of a layout.
func (StoreLayout) SpaceAt(folder string) (Place, bool) { return SpaceAt(folder) }

// SpaceFolder: the function SpaceFolder, asked of a layout.
func (StoreLayout) SpaceFolder(name string) string { return SpaceFolder(name) }

// StoreWords: the function StoreWords, asked of a layout.
func (StoreLayout) StoreWords(text string) []StoreWord { return StoreWords(text) }

// TaskFilesFolder: the function TaskFilesFolder, asked of a layout.
func (StoreLayout) TaskFilesFolder(owner taskmodel.Owner, id string) (string, bool) {
	return TaskFilesFolder(owner, id)
}

// UploadFolderGlobs: the function UploadFolderGlobs, asked of a layout.
func (StoreLayout) UploadFolderGlobs() []string { return UploadFolderGlobs() }

// UploadIn: the function UploadIn, asked of a layout.
func (StoreLayout) UploadIn(rel string, starOK func(part string) bool) (string, bool) {
	return UploadIn(rel, starOK)
}

// Uploads: Place's method Uploads, asked of a layout.
func (StoreLayout) Uploads(p Place) (string, bool) { return p.Uploads() }

// UserFolder: the function UserFolder, asked of a layout.
func (StoreLayout) UserFolder(name string) string { return UserFolder(name) }

// UserMarkPlaced: the function UserMarkPlaced, asked of a layout.
func (StoreLayout) UserMarkPlaced(p string) bool { return UserMarkPlaced(p) }

// UsersFolder: the function UsersFolder, asked of a layout.
func (StoreLayout) UsersFolder() (string, bool) { return UsersFolder() }
