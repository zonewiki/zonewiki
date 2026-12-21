package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
)

// A space's title comes along through an export and an import of a wiki
// in format 4: the imported space's file still says it (6d F3).
func TestTransferTitleRoundTrip(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{
		people.SpaceFileName("dev"):  "title = Dev team\nmembers = alice:owns\nlisted = yes\n",
		people.SpaceFileName("main"): "title = Our wiki\nmembers = everyone:writes\n",
	})
	file := transferSpacesExport(t, data)
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to); err != nil {
		t.Fatalf("import: %v", err)
	}
	for space, title := range map[string]string{"dev": "Dev team", "main": "Our wiki"} {
		b, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(people.SpaceFileName(space))))
		if err != nil || !strings.Contains(string(b), "title = "+title+"\n") {
			t.Errorf("the imported %s's file %q (%v), want its title", space, b, err)
		}
	}
	wk := wiki.NewWiki()
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := r.openWiki(wk, transferSpacesEnv(to)); err != nil {
		t.Fatalf("the imported wiki: %v", err)
	}
	if sp, ok := wk.Access.Space("dev"); !ok || sp.Title != "Dev team" {
		t.Errorf("the imported wiki's dev: %+v %v, want its title", sp, ok)
	}
}
