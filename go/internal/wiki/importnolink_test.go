package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/mdimport"
	"zonewiki/internal/refusal"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// ConvertImport refuses an import a link of whose notes can't be
// written (mdimport.NoLinkError), naming the note's page, in the user's
// words; an import whose links are all written plans as before.
func TestImportNoLinkIsARefusal(t *testing.T) {
	wk := wikitest.New(t, nil)
	wi := wiki.WaitingImport{ID: "importnolink", Folder: "vault", Name: "vault"}
	if err := os.MkdirAll(wi.Notes(wk), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"a.md": "[[b#Sec]]\n", "b.md": "# B\n## Sec\n"} {
		if err := os.WriteFile(filepath.Join(wi.Notes(wk), name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := mdimport.Options{Folder: "vault", PagePart: func(string) bool { return true },
		FileName: func(want string) (string, error) { return want, nil }}
	opts.Link = func(slug string) (string, bool) { return slug, true }
	if plan, err := wk.ConvertImport(wi, opts); err != nil || plan == nil {
		t.Fatalf("every link written: %v, %v", plan, err)
	}
	opts.Link = func(slug string) (string, bool) { return "", false }
	_, err := wk.ConvertImport(wi, opts)
	if _, ok := refusal.RefusalOf(err); !ok || !strings.Contains(err.Error(), "vault/b") || strings.Contains(err.Error(), "mdimport") {
		t.Errorf("no link written: %v; want a refusal naming vault/b", err)
	}
}
