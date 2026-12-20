// The format's rewrite of the links to uploads in a page's or a task's
// text (design-6c section 3, 6c2b): an old absolute link to a space's
// upload (with the site's address or not) becomes, for the new layout,
// a relative link from a page of the same space or the address of
// another space's upload; a task's file's old address its address under
// place.UploadsPrefix. Relative links stay as written: they resolve to
// the same file from the page's new place (ResolveUploadIn refuses any
// that leaves its space).

package reformat

import (
	"net/url"
	"path"
	"strings"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
)

// uploads: text with its old absolute links to the uploads of spaces
// rewritten (pages.WalkFormatUploads, upload: only where a link stands,
// never an address in words or in an attribute that is no link's); text
// as it is, reported, where two of them overlap. One where no link stands
// (Unlinked) stays, reported where it names a file the run moves
// (unlinked).
func (r *linkRewrite) uploads(text string) string {
	host := r.pl.host()
	there := func(target string) bool {
		u, ok := pages.ParseUploadRef(target, host)
		return ok && r.pl.OldFile(oldUploadRel(u))
	}
	abs := func(u pages.UploadRef) (string, bool) {
		if u.Unlinked {
			return r.unlinked(u)
		}
		return r.upload(u)
	}
	out, ok := pages.WalkFormatUploads(text, host, there, abs)
	if !ok {
		r.left("two links to uploads that overlap")
	}
	return out
}

// upload: the link u to an upload as the new layout writes it, from the
// text's new place: to a file of the text's own space relative from its
// page (pagefiles.UploadHref), else (another space's, a task's text) by
// its address (pagefiles.UploadAddressURL), the site's address before it
// kept; escaped for raw HTML where it stands there. False, reported,
// where the old head has no such file (but for an address of a space not
// renamed, which still names what it named: not reported), it is an
// orphan's or can't be written: it never names a space but the one the
// old link named.
func (r *linkRewrite) upload(u pages.UploadRef) (string, bool) {
	oldRel := oldUploadRel(u)
	newRel, ok := r.pl.Moved(oldRel)
	sp, spOK := r.pl.spaceOf(oldRel)
	switch {
	case ok && spOK && !r.pl.OldFile(oldRel) && u.Addr && !sp.Renamed:
		return "", false // to no file, but by an address that names the same in the new layout
	case !ok || !spOK || !r.pl.OldFile(oldRel):
		return r.left(writtenUpload(u))
	}
	p := r.pl.renamed(sp.Place)
	out := u.Site + pagefiles.UploadAddressURL(p, u.File)
	if key, _, _ := strings.Cut(newRel, "/"+uploadsDir()+"/"); key == r.newKey && r.newRel != "" {
		out, ok = pagefiles.UploadHref(place.SpaceStores, p, r.newRel, u.File)
	}
	out += u.Keep
	if ok && u.HTML {
		out, ok = pages.AttrHref(out, u.Srcset)
	}
	if !ok || out == "" {
		return r.left(writtenUpload(u))
	}
	r.report.Rewritten++
	return out, true
}

// unlinked: never a rewrite of u, an old path to an upload where no link
// stands; reported where it names a file of the old head the run moves
// and stops naming it (not an address of a space not renamed, which
// names it still). In words a sentence's mark after the name ("see
// /_assets/m.png.") is taken off where the name with it is no file.
func (r *linkRewrite) unlinked(u pages.UploadRef) (string, bool) {
	oldRel := oldUploadRel(u)
	if !r.pl.OldFile(oldRel) && u.Keep == "" {
		u.File = strings.TrimRight(u.File, ".,;:!?")
		oldRel = oldUploadRel(u)
	}
	_, moved := r.pl.Moved(oldRel)
	sp, spOK := r.pl.spaceOf(oldRel)
	if moved && spOK && r.pl.OldFile(oldRel) && (!u.Addr || sp.Renamed) {
		r.left(writtenUpload(u))
	}
	return "", false
}

// uploadsDir: the name of a space's uploads' folder, in either layout
// (place.StoreLayout.Uploads); "." where there is none, which no file of
// the old head is in: every upload's link then left and reported.
func uploadsDir() string {
	dir, _ := place.OneStore.Uploads(place.Everyone())
	return path.Base(dir)
}

// taskUpload: the address of a task's file under place.UploadsPrefix
// (/uploads/_tasks/<id>/<file>) for raw, a link's path (the site's address
// taken off), where it is a task's file's old address
// (/_tasks/files/<id>/_assets/<file>); false for any other path. A task's
// id doesn't move, so the address names the file it named.
func (r *linkRewrite) taskUpload(raw string) (string, bool) {
	p, err := url.PathUnescape(raw)
	if err != nil || strings.HasPrefix(p, place.UploadsPrefix) {
		return "", false
	}
	at, ok := place.ParseUploadPath(p)
	if !ok || at.Task == "" {
		return "", false
	}
	r.report.Rewritten++
	return pagefiles.UploadAddressURL(place.PlaceOfTask(at.Task), at.File), true
}

// oldUploadRel: the rel the old layout keeps the upload u's file at:
// _assets/<file> for the main space's, its space's folder's
// (spaces/dev/_assets/<file>, spaces/~/alice/journal/_assets/<file>).
func oldUploadRel(u pages.UploadRef) string {
	folder := ""
	if name := place.UploadSpaceName(u.Folder); name != "" {
		folder, _ = place.OneStore.AddressedFolder(name)
	}
	return path.Join(folder, uploadsDir(), u.File)
}

// writtenUpload: the link u as the text wrote it, near enough to report:
// its site, path and what follows.
func writtenUpload(u pages.UploadRef) string {
	if u.Addr {
		space := place.UploadSpaceName(u.Folder)
		if space == "" {
			space = place.MainSpaceName
		}
		return u.Site + place.UploadsPrefix + space + "/" + u.File + u.Keep
	}
	return u.Site + "/" + path.Join(u.Folder, uploadsDir(), u.File) + u.Keep
}

// host: the host of the site's address (the settings' base-url), lower
// case, what pages.ParseUploadRef takes for the wiki's own; "" where none
// is set.
func (pl *Plan) host() string {
	u, err := url.Parse(pl.settings.BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// spaceOf: the row of the spaces table whose space the old layout reads
// oldRel in; false for an orphan's.
func (pl *Plan) spaceOf(oldRel string) (Space, bool) {
	key, _, _, ok := pl.moved(oldRel)
	for _, sp := range pl.Spaces {
		if ok && sp.Key == key {
			return sp, true
		}
	}
	return Space{}, false
}
