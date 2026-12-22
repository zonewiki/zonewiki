package semantic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The cache file loses the pages and tasks named and the vectors only they
// used, and keeps what another version wrote; one that isn't a cache is an
// error and stays.
func TestDropSavedTakesPagesTasksAndTheirVectors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "embeddings.json")
	gone := func(slug string) bool { return strings.HasPrefix(slug, "dev/") }
	there := func(id string) bool { return id == "t1" }
	if err := DropSaved(path, gone, there); err != nil {
		t.Fatalf("no file: %v", err)
	}
	cache := `{"later":7,"model":"other","pages":{"dev/plan":{"stamp":"1","chunks":[["h1","markedtext"],["h2","both"]]},"dev2/plan":{"stamp":"2","chunks":[["h2","both"]]}},` +
		`"tasks":{"t1":"h3","t2":"h4"},"vectors":{"h1":"a","h2":"b","h3":"c","h4":"d","h5":"e"},"version":1}`
	if err := os.WriteFile(path, []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := DropSaved(path, gone, there); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		want := `{"later":7,"model":"other","pages":{"dev2/plan":{"stamp":"2","chunks":[["h2","both"]]}},"tasks":{"t1":"h3"},"vectors":{"h2":"b","h3":"c","h5":"e"},"version":1}`
		if string(b) != want {
			t.Fatalf("%s\nwant\n%s", b, want)
		}
	}
	for _, bad := range []string{`{"pages":{"dev/markedpage"`, `{}`, ``, `{"pages":{"dev/markedpage":3}}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := DropSaved(path, gone, there); err == nil || strings.Contains(err.Error(), "markedpage") {
			t.Errorf("%q: %v", bad, err)
		}
		if b, _ := os.ReadFile(path); string(b) != bad {
			t.Errorf("%q written over: %q", bad, b)
		}
	}
}
