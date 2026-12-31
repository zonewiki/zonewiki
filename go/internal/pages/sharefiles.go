// The files a share link shows with its page: those the page's text and
// sources, made fit for strangers, link to in the uploads of the link's own
// place, that are there and for sharing. Which those are is said here alone,
// for the page's render, for the door that serves one and for Holds; of them
// one is served only where the render's page has its address (ShareShows), as
// a text can name a file that its page doesn't show (in code, in a reference
// that nothing uses), and uploadLinks takes too many rather than miss one. One that
// isn't there, one not for sharing and one the store can't look at are left
// out alike, so that the page says the same of each.

package pages

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/place"
)

// ShareShows: whether the page a stranger gets of text and sources, with these
// files to show, shows the file asked for: the render's to say, not a door's.
type ShareShows func(text string, sources []string, files map[string]place.Place) bool

// OpenFile: the file name, one of Files that the page shows (shows), open to
// be sent once Holds has said yes; it is the caller's to close.
// access.ErrNoShare for any other name and for one that can't be opened by
// now, which is logged where it isn't gone: an upload's address answers both
// with a 404 too.
func (o *OpenedShare) OpenFile(name string, shows ShareShows) (fs.File, error) {
	if _, linked := o.Files[name]; !linked || !shows(o.Text, o.Sources, o.Files) {
		return nil, access.ErrNoShare
	}
	f, err := o.open(name)
	if err != nil {
		return nil, access.ErrNoShare
	}
	o.opened, o.shows = name, shows
	return f, nil
}

// fileServed: what came of a look at the file name that the shared page page
// names, or of its opening (did): err, which a stranger isn't told, is
// logged, cut short, once while it lasts; one that isn't there is no matter.
func (pg *Pages) fileServed(page, did, name string, err error) {
	of := fmt.Sprintf("%s %.200s", did, name)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		pg.shareSaid.Answered(page, of)
		return
	}
	pg.shareSaid.Failed(page, of, fmt.Sprintf("the file %.200s of the shared page %s can't be served: %.200v", name, page, atomicfile.WithoutPath(err)))
}

// giveFiles puts into o the files its page links to; hold: whether they still
// hold, the page's text being this one by now (Holds). For a file opened, the
// words a stranger reads are asked again only where they changed.
func (pg *Pages) giveFiles(o *OpenedShare, view shareView) (hold func(text string) bool) {
	page, at, hosts, was := o.Rel, o.Place, o.Hosts, sharedWords{Text: o.Text, Sources: o.Sources}
	o.open = func(name string) (fs.File, error) {
		f, err := pg.OpenUpload(at, name)
		pg.fileServed(page, "open", name, err)
		return f, err
	}
	o.Files = pg.shareFiles(at, page, hosts, was)
	linked := maps.Clone(o.Files)
	view.reaches = o.reached.has // names nothing: this text isn't sent
	return func(text string) bool {
		if o.opened == "" {
			for name := range linked {
				if !pg.shareShowsFile(at, page, name) {
					return false
				}
			}
			return true
		}
		now := view.of(text, page)
		if now.Text == was.Text && slices.Equal(now.Sources, was.Sources) {
			return pg.shareShowsFile(at, page, o.opened)
		}
		files := pg.shareFiles(at, page, hosts, now)
		_, linked := files[o.opened]
		return linked && o.shows(now.Text, now.Sources, files)
	}
}

// shareFiles: OpenedShare's Files for w, the words of the page.
func (pg *Pages) shareFiles(at place.Place, page string, hosts []string, w sharedWords) map[string]place.Place {
	files := map[string]place.Place{}
	for name := range pg.shareLinked(at, page, hosts, w.Text, w.Sources) {
		if pg.shareShowsFile(at, page, name) {
			files[name] = at
		}
	}
	return files
}

// shareLinked: the names in the uploads of the place at that text and
// sources, the page's as strangers read them, link to (uploadLinks), there or
// not. A file of any other place, a task's or another space's of the same
// people, is none.
func (pg *Pages) shareLinked(at place.Place, page string, hosts []string, text string, sources []string) map[string]bool {
	looks := uploadLooks{pg, map[place.Place]map[string]*uploadLook{}, map[place.Place]uploadNames{}}
	names := map[string]bool{}
	for _, t := range append([]string{text}, sources...) {
		lower := strings.ToLower(t)
		for _, host := range append([]string{""}, hosts...) { // "": addresses without a host
			if host != "" && !strings.Contains(lower, "//"+host+"/") {
				continue
			}
			for _, u := range pg.uploadLinks(t, page, at, host, looks.there(page, at, host)) {
				if u.place == at {
					names[u.file] = true
				}
			}
		}
	}
	return names
}

// shareShowsFile: the file name of the place at's uploads is there and may be
// shown with the page, as shareShows says it of a page.
func (pg *Pages) shareShowsFile(at place.Place, page, name string) bool {
	rel, ok := pg.UploadPath(at, name)
	if !ok {
		return false
	}
	seen, hidden := pg.ShownFileTo(access.Nobody(), true, rel, func() bool {
		p, ok := pg.SharePlace(page, false)
		return ok && p == at
	})
	if !seen || hidden {
		return false
	}
	_, err := pg.StatUpload(at, name)
	pg.fileServed(page, "look", name, err)
	return err == nil
}
