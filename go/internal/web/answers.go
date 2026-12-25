// The errors every route of the package answers alike: a bad request, an
// error of the server's own (serverError), a part of the wiki that couldn't
// be read (partUnread), and an error's text without the server's paths
// (withoutDataPath).

package web

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/wiki"
)

func badRequestPage(w http.ResponseWriter) { http.Error(w, "Bad Request", http.StatusBadRequest) }

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// partUnread answers a list that can't be shown as a part of the wiki its
// asker sees couldn't be read (err, for the log alone): 500, in words
// that name no part (MsgPartUnread), after said where it isn't "".
func partUnread(w http.ResponseWriter, r *http.Request, err error, said string) {
	oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, strings.TrimSpace(said+" "+wiki.MsgPartUnread.With().String()), http.StatusInternalServerError)
}

// withoutDataPath: err as a page says it to whoever sent the request (an
// admin, a group's owner, a user changing their own settings, someone
// with a link, not signed in): each path into the wiki's folder as the
// file's name in it (.zone/config, .zone/links), the folder itself (gone
// with its disk, say) in words, and what a file's error names outside it by
// its name alone, never the server's path; the log has the whole error
// where one was taken out.
func (sv *Server) withoutDataPath(err error) string {
	said, data := err.Error(), sv.wk.Store.Cfg.Data
	if data != "" {
		data = filepath.Clean(data)
		said = filesSaid(data, said, err)
		// In other words (git's, an error told with %v): the folder itself,
		// where its path ends there, then what lies in it.
		itself := regexp.MustCompile(regexp.QuoteMeta(data) + `/*(\.*(?:[\s'"` + "`" + `:,;)\]>]|$))`)
		said = itself.ReplaceAllString(said, wikiFolderSaid+"$1")
		said = strings.ReplaceAll(said, data+string(filepath.Separator), "")
	}
	if said != err.Error() {
		oplog.Logf("refused, said without the server's path: %v", err)
	}
	return said
}

// wikiFolderSaid: the wiki's folder itself, as withoutDataPath names it.
const wikiFolderSaid = "the wiki's folder"

// filesSaid: said, a text that holds err's, with the paths of each file's
// and link's error in err (joined ones too) as fileSaid names them.
func filesSaid(data, said string, err error) string {
	switch e := err.(type) {
	case *fs.PathError:
		short := fs.PathError{Op: e.Op, Path: fileSaid(data, e.Path), Err: e.Err}
		said = strings.ReplaceAll(said, e.Error(), short.Error())
	case *os.LinkError:
		short := os.LinkError{Op: e.Op, Old: fileSaid(data, e.Old), New: fileSaid(data, e.New), Err: e.Err}
		said = strings.ReplaceAll(said, e.Error(), short.Error())
	case interface{ Unwrap() []error }:
		for _, one := range e.Unwrap() {
			said = filesSaid(data, said, one)
		}
		return said
	}
	if in := errors.Unwrap(err); in != nil {
		return filesSaid(data, said, in)
	}
	return said
}

// fileSaid: the file at path as withoutDataPath names it, the wiki's
// folder being data.
func fileSaid(data, path string) string {
	switch rel, err := filepath.Rel(data, path); {
	case !filepath.IsAbs(path):
		return path
	case err == nil && rel == ".":
		return wikiFolderSaid
	case err == nil && filepath.IsLocal(rel):
		return filepath.ToSlash(rel)
	}
	return filepath.Base(path)
}
