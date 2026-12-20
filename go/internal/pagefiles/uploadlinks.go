// Relative links to uploads: a page's link to a file of its own space's
// uploads, written from the page's own file ("_assets/a.png" at the
// space's top, "../_assets/a.png" one folder down), so the space's folder
// read as files shows the file too. Here they are only read and written;
// what renders them and keeps them right on a move is elsewhere.

package pagefiles

import (
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// ResolveUpload: the file of p's uploads that href, a link's target on the
// page kept at pageRel (its path in the wiki, "spaces/dev/recipes/soup.md")
// whose place is p, reaches: ok only where href, walked from the page's
// folder, ends in p's own uploads' folder (UploadRel(p, name)) with name
// one an upload can have (UploadNamed). The wiki's guide's links reach the
// main space's uploads, where its uploads are kept (UploadPlace): the
// caller maps a guide's p to Everyone itself before UploadRel or UploadURL.
//
// p must be PlaceOf(pageRel), of the very rel resolved (on a move, the
// page's old rel's place, not the target's): which folders are private
// spaces is the settings', which this can't read, so a personal p given
// for a page of one of its user's private spaces is not caught, and
// resolves in the personal space's uploads (the same user's files).
//
// Refused (ok false), never clamped: a ".." above p's folder, which also
// keeps a private space's link from its user's personal space; a link
// anywhere but p's uploads' folder (".zone/…", "spaces/…" from a main
// page, "_tasks/files/…", a private space's "journal/_assets/…" from its
// user's personal space); a scheme, a leading "/" or "\\" anywhere, an
// empty part, a control character, a part that is "." or ".." only once
// decoded ("%2E%2E"), an encoded "/"; a page not in p's folder, no one's
// and a task's place. The file's name comes from the walk, never from a
// string compared with pageRel, so a page's path in another case
// ("Spaces/Dev/x.md", as PlaceOf folds it) resolves as its place's.
func ResolveUpload(p place.Place, pageRel, href string) (name string, ok bool) {
	return ResolveUploadIn(place.OneStore, p, pageRel, href)
}

// ResolveUploadIn: ResolveUpload under the layout l, pageRel read as l
// keeps it (under SpaceStores a main page's is main/…). ResolveUpload is
// it under OneStore, for the callers not yet handed the layout (R7g's;
// R7h removes it).
func ResolveUploadIn(l place.StoreLayout, p place.Place, pageRel, href string) (name string, ok bool) {
	inside, ok := pageInPlace(l, p, pageRel)
	if !ok {
		return "", false
	}
	if p.WikiGuide() {
		p = place.Everyone() // the guide keeps no uploads: the main space's (UploadPlace)
	}
	parts, ok := uploadLinkParts(href)
	if !ok {
		return "", false
	}
	at := append([]string(nil), inside...)
	for _, part := range parts {
		switch part {
		case ".":
		case "..":
			if len(at) == 0 {
				return "", false // above the space's folder: refused, not clamped
			}
			at = at[:len(at)-1]
		default:
			at = append(at, part)
		}
	}
	if len(at) != 2 || at[0] != "_assets" || !uploadLinkName(at[1]) {
		return "", false
	}
	return at[1], true
}

// uploadLinkParts: href, a link's target, without its query and fragment,
// as its "/"-separated parts, each decoded once (uploadLinkPart); ok false
// for an empty target, a leading "/", a backslash, a scheme or anything a
// browser might take for one (a ':' in the first part), or a part
// uploadLinkPart refuses.
func uploadLinkParts(href string) ([]string, bool) {
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		href = href[:i]
	}
	first, _, _ := strings.Cut(href, "/")
	if href == "" || strings.HasPrefix(href, "/") || strings.ContainsRune(href, '\\') || strings.ContainsRune(first, ':') {
		return nil, false
	}
	raws := strings.Split(href, "/")
	parts := make([]string, len(raws))
	for i, raw := range raws {
		part, ok := uploadLinkPart(raw)
		if !ok {
			return nil, false
		}
		parts[i] = part
	}
	return parts, true
}

// UploadHref: the relative link from the page kept at pageRel, in the
// place p (the caller's PlaceOf(pageRel)), to name in p's uploads,
// percent-encoded as UploadURL encodes it: what ResolveUpload reads back
// as name. ok false where ResolveUpload would refuse it: a name no upload
// can have, a page not in p's folder, no one's place or a task's. A
// personal p for a page of its user's private space isn't caught (see
// ResolveUpload): the link it writes is one the right p refuses.
func UploadHref(l place.StoreLayout, p place.Place, pageRel, name string) (string, bool) {
	inside, ok := pageInPlace(l, p, pageRel)
	if !ok || !uploadLinkName(name) {
		return "", false
	}
	return strings.Repeat("../", len(inside)) + mdtext.PathURL("_assets", name)[1:], true
}

// pageInPlace: the folders of the page kept at pageRel below the top of
// p's folder under the layout l, the one its uploads' folder is in (the
// wiki's top for everyone's and the guide's under OneStore, main under
// SpaceStores); ok false where pageRel is no page's clean path, isn't in
// that folder, or p keeps no uploads a page may link to (no one's; a
// task's, where no page is).
func pageInPlace(l place.StoreLayout, p place.Place, pageRel string) ([]string, bool) {
	dirs, ok := pageDirs(pageRel)
	switch {
	case !ok:
		return nil, false
	case p.WikiGuide():
		p = place.Everyone() // the guide's uploads are the main space's (UploadPlace)
	case !p.Shared() && !p.Personal() && !p.ForMembers():
		return nil, false // no one's, a task's: no page links to their uploads
	}
	uploads, ok := l.Uploads(p)
	top, isFolder := strings.CutSuffix("/"+uploads, "/_assets")
	top = strings.TrimPrefix(top, "/")
	switch {
	case !ok || !isFolder:
		return nil, false
	case top == "":
		// the main space at the wiki's top (OneStore): no page of its is
		// in spaces/ (PlaceOf): a page below a first folder that, folded,
		// makes a path in it a made space's
		if len(dirs) > 0 && l.InSpaceFolder(place.FoldName(dirs[0])+"/x") {
			return nil, false
		}
		return dirs, true
	}
	return belowTop(l, top, pageRel, dirs)
}

// belowTop: dirs, the folders of the page at pageRel, below the place's
// folder top (not ""); false where the page is not below it.
func belowTop(l place.StoreLayout, top, pageRel string, dirs []string) ([]string, bool) {
	// the store pageRel is kept in, as the layout reads it: its folder
	// is the store's name as spelled, compared exactly; below it, inside
	// the store, t is a folded name (PlaceOf's fold under OneStore)
	key, _, ok := place.StoreOf(l, pageRel)
	topParts := strings.Split(top, "/")
	if !ok || len(dirs) < len(topParts) {
		return nil, false
	}
	stored := 0
	if store := place.StoreFolder(key); store != "" {
		stored = len(strings.Split(store, "/"))
	}
	for i, t := range topParts {
		if i < stored && dirs[i] != t || !strings.EqualFold(dirs[i], t) {
			return nil, false
		}
	}
	return dirs[len(topParts):], true
}

// pageDirs: the folders pageRel, a page's path in the wiki, lies in; ok
// false where it is none: empty, not clean, from the root or above the
// wiki's top, with a control character or a backslash.
func pageDirs(pageRel string) ([]string, bool) {
	if pageRel == "" || path.Clean(pageRel) != pageRel || strings.HasPrefix(pageRel, "/") ||
		pageRel == ".." || strings.HasPrefix(pageRel, "../") || strings.ContainsFunc(pageRel, mdtext.BadNameRune) {
		return nil, false
	}
	dirs := strings.Split(pageRel, "/")
	return dirs[:len(dirs)-1], true
}

// uploadLinkName: name is one an upload can have (UploadNamed) and a link
// to it can spell (UTF-8, as uploadLinkPart reads a link).
func uploadLinkName(name string) bool { return UploadNamed(name) && utf8.ValidString(name) }

// uploadLinkPart: raw, one "/"-separated part of a link's target, decoded
// once; ok false for an empty part, one that doesn't decode, holds an
// encoded "/" or "\\", a control character or no UTF-8, or is "." or ".."
// only once decoded (a browser walks "%2E%2E" as "..": refused rather than
// guessed at).
func uploadLinkPart(raw string) (string, bool) {
	part, err := url.PathUnescape(raw)
	switch {
	case err != nil, part == "", strings.ContainsAny(part, "/\\"), !utf8.ValidString(part),
		strings.ContainsFunc(part, unicode.IsControl):
		return "", false
	case (part == "." || part == "..") && part != raw:
		return "", false
	}
	return part, true
}
