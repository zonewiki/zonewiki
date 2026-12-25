package web

import (
	"fmt"
	"io/fs"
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
