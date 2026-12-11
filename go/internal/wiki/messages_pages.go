// Messages of the pages: page operations (content's pageops*.go), imports,
// places' folders, the search, uploads, room and the example pages, in
// the order of their calls.

package wiki

import "zonewiki/internal/access"

// Uploading a zip to import (importUpload).
const (
	MsgImportZipTooLarge message = "The zip is too large: an upload may be at most %s (upload-max in the wiki's settings)."
	MsgImportChooseZip   message = "Choose the zip file to import."
)

// Unpacking the zip (UnpackImport).
const (
	msgImportTooManyFiles   message = "The zip holds more than %d files and folders, more than one import takes. Import its folders in parts, each into a folder of its own; links between the parts then lead nowhere until you point them again."
	msgImportNoRoom         message = "The wiki has no room for what the zip holds: it has room for %s more."
	msgImportUnpacksTooMuch message = "The zip holds too much: it may unpack to at most %s."
	msgImportZipBroken      message = "Nothing was imported: %s."
)

// Converting the zip's notes (ConvertImport).
const (
	msgImportNoNotes message = "The zip holds no markdown notes (.md files): there is nothing to import."
)

// Moving a place's folder into another place (moveFolderInto).
const (
	msgShareFolderExists message = "There is a folder %q in the wiki already: give the pages' folder another name."
)

// Adding the example pages (ExamplePagesOp).
const (
	msgPageNoHome message = "No home page"
)

// Who sees what is kept in a place (PlaceWho): everyone, the main space
// without everyone in it (its title and its people, or nobody), one user,
// a group (its name and its people, or nobody), nobody.
const (
	msgPlaceWhoNobody = access.MsgPlaceWhoNobody
)

// Linking to a new page in a folder (LinkNewOp); a space's page that
// isn't there (spaceops.go).
const (
	msgNoPage = access.MsgNoPage
)
