// Messages of the pages: imports (imports.go) and the example pages
// (gettingstarted.go), in the order of their calls.

package wiki

// Uploading a zip to import (importUpload, ImportSpace).
const (
	MsgImportZipTooLarge message = "The zip is too large: an upload may be at most %s (upload-max in the wiki's settings)."
	MsgImportChooseZip   message = "Choose the zip file to import."
	MsgImportChooseSpace message = "Choose the Space the pages go into."
	msgImportSpaceGone   message = "You can't import into that space (any more): choose another Space."
	MsgImportGone        message = "This import isn't waiting any more: it was imported or cancelled, replaced by a newer upload, or past its hour. Upload the zip again from Import pages."
	MsgImportWorkFailed  message = "Nothing was imported: something went wrong on the server as the zip was unpacked and checked."
)

// Unpacking the zip (UnpackImport).
const (
	msgImportTooManyFiles   message = "The zip holds more than %d files and folders to import, more than one import takes. Import its folders in parts, each into a folder of its own; links between the parts then lead nowhere until you point them again."
	msgImportTooDeep        message = "The zip holds “%s”, which lies more than %d folders deep, one in another, deeper than an import takes. Move it up, or leave it out of the zip."
	msgImportListTooLong    message = "The zip holds too many files to look through. Zip only what is to be imported (of a DokuWiki its data/pages and data/media folders) and upload that."
	msgImportNoRoom         message = "The wiki has no room for what the zip holds: it has room for %s more."
	msgImportRoomChanged    message = "The wiki's room changed as the import began: try again."
	msgImportUnpacksTooMuch message = "The zip holds too much: it may unpack to at most %s."
	msgImportZipBroken      message = "Nothing was imported: %s."
)

// Converting the zip's notes (ConvertImport).
const (
	msgImportNoNotes message = "The zip holds no markdown notes (.md files): there is nothing to import."
	msgImportNoLink  message = "Nothing was imported: a link to “%s” can't be written where the notes are imported."
)

// Adding the example pages (ExamplePagesOp).
const (
	msgPageNoHome message = "No home page"
)
