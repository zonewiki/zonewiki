package web

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/wiki/wikitest"
)

// A file's error said to a user names no folder of the server: not the
// wiki's own, which a change of the settings makes again where it is gone
// (its disk not mounted), nor one outside it; the log has the whole error.
func TestWithoutDataPathNamesNoFolderOfTheServer(t *testing.T) {
	wk := wikitest.New(t, nil)
	sv := web(wk)
	data := wk.Store.Cfg.Data
	for _, c := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "mkdir", Path: data + "/", Err: syscall.EACCES}, "mkdir the wiki's folder: permission denied"},
		{&fs.PathError{Op: "open", Path: data + "-old/config", Err: syscall.EACCES}, "open config: permission denied"},
		{errors.Join(&fs.PathError{Op: "open", Path: filepath.Join(data, "a"), Err: syscall.EIO}, &fs.PathError{Op: "sync", Path: data, Err: syscall.EIO},
			fmt.Errorf("and: %w", &fs.PathError{Op: "open", Path: "/srv/secret/b", Err: syscall.EIO})),
			"open a: input/output error\nsync the wiki's folder: input/output error\nand: open b: input/output error"},
		{&fs.PathError{Op: "open", Path: "/srv/secret/a", Err: &fs.PathError{Op: "stat", Path: "/srv/secret/b", Err: syscall.EIO}}, "open a: stat b: input/output error"},
		{errors.New("fatal: cannot change to '" + data + "': gone"), "fatal: cannot change to 'the wiki's folder': gone"},
		{errors.New("fatal: no repository in " + data + "/"), "fatal: no repository in the wiki's folder"},
		{errors.New("fatal: " + data + "/~bob/.git and " + data + "/main are locked"), "fatal: ~bob/.git and main are locked"},
		{&fs.PathError{Op: "open", Path: filepath.Join(data, ".zone", "config"), Err: syscall.EACCES}, "open .zone/config: permission denied"},
		{&fs.PathError{Op: "open", Path: data, Err: syscall.EACCES}, "open the wiki's folder: permission denied"},
		{&fs.PathError{Op: "open", Path: "/srv/secret/config", Err: syscall.EROFS}, "open config: read-only file system"},
		{&os.LinkError{Op: "rename", Old: "/srv/secret/.config.tmp-1", New: "/srv/secret/config", Err: syscall.EACCES}, "rename .config.tmp-1 config: permission denied"},
	} {
		said := ""
		log := plaintest.StderrOf(t, func() { said = sv.withoutDataPath(fmt.Errorf("not changed: %w", c.err)) })
		if said != "not changed: "+c.want {
			t.Errorf("%v: said %q", c.err, said)
		}
		if !strings.Contains(log, c.err.Error()) {
			t.Errorf("%v: the log says %q", c.err, log)
		}
	}
}

// The wiki's folder gone from under a running server, a link to nowhere in
// its place, so that root can't make it again either: the Users tab says why
// a reset link wasn't made without the server's path to the folder, and the
// log says it whole.
func TestLinkNotMadeNamesNoWikiFolder(t *testing.T) {
	wk := raceWiki(t)
	h, bob, data := web(wk).NewHandler(), gateSession(t, wk, "bob"), wk.Store.Cfg.Data
	away := data + "-away"
	if err := os.Rename(data, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(os.Remove(data), os.Rename(away, data)); err != nil {
			t.Error(err)
		}
	})
	if err := os.Symlink(away+"/gone", data); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/admin/users/alice/reset", nil)
	req.Host = "localhost"
	req.AddCookie(bob)
	w := httptest.NewRecorder()
	log := plaintest.StderrOf(t, func() { h.ServeHTTP(w, req) })
	body := html.UnescapeString(w.Body.String())
	if w.Code != http.StatusConflict || strings.Contains(body, data) || !strings.Contains(body, "not made: mkdir the wiki's folder: file exists") {
		t.Errorf("%d %s", w.Code, body)
	}
	if !strings.Contains(log, "refused, said without the server's path: mkdir "+data+": file exists") {
		t.Errorf("the log says %q", log)
	}
}
