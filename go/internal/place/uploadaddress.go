// The addresses of uploads, old and new, read by one parser
// (ParseUploadPath) for the routes, the assistants' bearer match and
// read_file; whose place an address names is Shared.UploadFor's.

package place

import (
	"path"
	"slices"
	"strings"
)

// UploadsPrefix: the one prefix every upload is served under:
// /uploads/<space>/<file>, the space as an address names it (MainSpaceName
// for the main space and the wiki's guide, "dev", "~alice",
// "~alice/journal"), and a task's file under TaskUploadsSpace,
// /uploads/_tasks/<id>/<file>, or, of the task in one space alone,
// /uploads/_tasks/<id>@<space>/<file> (TaskRefText, the space's slashes as
// they are). The older forms (/_assets/<file>,
// /spaces/<space>/_assets/<file>, /_tasks/files/<id>/_assets/<file>) are
// served as they always were.
const UploadsPrefix = "/uploads/"

// TaskUploadsSpace: the space segment of a task's file's address under
// UploadsPrefix: no space can be called so (SpaceName takes no "_").
const TaskUploadsSpace = "_tasks"

// assetsDir: the folder a place keeps its uploads in, in its own folder.
const assetsDir = "_assets"

// UploadAt: what an address of an upload names, before anyone asks whose
// it is: the main space's (Main), a task's (Task, a reference ParseTaskRef
// reads: its id, or with a space, unchecked), or the space
// whose folder AddressedFolder(Space) is ("dev", "~alice",
// "~alice/journal", unchecked: PlaceAt judges it), and the file.
type UploadAt struct {
	Main  bool
	Task  string
	Space string
	File  string
}

// ParseUploadPath: the upload a URL's path names (decoded, without the
// site, query and fragment: url.URL.Path), in any of the forms it is
// served under, old and new (UploadsPrefix). ok false for any other path:
// another number of segments, an empty, "." or ".." segment, a backslash,
// /uploads/main/… with more than a file. Only the shape is read: whose
// the space is, and whether the file's name is one an upload can have,
// is for the asker to judge (Access.UploadAt, UploadPath).
func ParseUploadPath(p string) (UploadAt, bool) {
	rest, found := strings.CutPrefix(p, "/")
	seg := strings.Split(rest, "/")
	if !found || slices.ContainsFunc(seg, badSegment) {
		return UploadAt{}, false
	}
	if seg[0] == strings.Trim(UploadsPrefix, "/") {
		return uploadsAt(seg[1:])
	}
	return olderUploadAt(seg)
}

// badSegment: a segment no address of an upload has: empty, "." or "..",
// or holding a backslash.
func badSegment(s string) bool {
	return s == "" || s == "." || s == ".." || strings.Contains(s, `\`)
}

// olderUploadAt: ParseUploadPath of the forms before UploadsPrefix:
// /_assets/<file>, /spaces/<space>/_assets/<file> (a private space's
// /spaces/~<user>/<name>/_assets/<file>), /_tasks/files/<id>/_assets/<file>.
func olderUploadAt(seg []string) (UploadAt, bool) {
	n := len(seg)
	last := seg[n-1]
	switch {
	case n == 2 && seg[0] == assetsDir:
		return UploadAt{Main: true, File: last}, true
	case n >= 4 && seg[0] == SpacesDir && seg[n-2] == assetsDir && (n == 4 || n == 5 && strings.HasPrefix(seg[1], UserMark)):
		return UploadAt{Space: strings.Join(seg[1:n-2], "/"), File: last}, true
	case n == 5 && path.Join(seg[0], seg[1]) == TaskFilesDir && seg[3] == assetsDir && !strings.Contains(seg[2], "@"):
		return UploadAt{Task: seg[2], File: last}, true
	}
	return UploadAt{}, false
}

// uploadsAt: ParseUploadPath of the segments after UploadsPrefix. A task's
// reference is one segment, or with a space of more ("<id>@~/alice/home")
// all of them up to the file.
func uploadsAt(seg []string) (UploadAt, bool) {
	n := len(seg)
	if n < 2 {
		return UploadAt{}, false
	}
	last := seg[n-1]
	switch {
	case seg[0] == MainSpaceName:
		if n == 2 {
			return UploadAt{Main: true, File: last}, true
		}
	case seg[0] == TaskUploadsSpace:
		if n == 3 || n > 3 && strings.Contains(seg[1], "@") {
			return UploadAt{Task: strings.Join(seg[1:n-1], "/"), File: last}, true
		}
	case n == 2 || n == 3 && strings.HasPrefix(seg[0], UserMark):
		return UploadAt{Space: strings.Join(seg[:n-1], "/"), File: last}, true
	}
	return UploadAt{}, false
}

// UploadsSpace: the space segment of the address of the place's uploads
// under UploadsPrefix, what ParseUploadPath reads back: MainSpaceName for
// the main space and the wiki's guide, "dev", "~alice", "~alice/journal",
// a task's TaskUploadsSpace and its id with its space ("_tasks/<id>@dev").
// ok false for no one's, which no address names, and a task's without a
// space.
func (p Place) UploadsSpace() (string, bool) {
	folder, ok := p.AddressFolder()
	switch {
	case !ok:
		return "", false
	case p.Kind == OfTask:
		_, ok := OwnerSpace(p.Copy)
		return TaskUploadsSpace + "/" + TaskRefText(p.Name, p.Copy), ok
	case folder == "":
		return MainSpaceName, true
	}
	return strings.TrimPrefix(folder, SpacesDir+"/"), true
}
