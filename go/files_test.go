package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zonewiki licenses prints every license file the binary holds: Zonewiki's,
// THIRD_PARTY_LICENSES and each vendored library's.
func TestLicensesCommand(t *testing.T) {
	var out, errs bytes.Buffer
	if code := licensesMain(nil, &out, &errs); code != 0 {
		t.Fatalf("%d: %s", code, errs.String())
	}
	text := out.String()
	vendored, _ := filepath.Glob(filepath.Join("..", "public", "vendor", "*", "LICENSE"))
	if len(vendored) < 5 {
		t.Fatalf("%d vendored licenses", len(vendored))
	}
	for _, p := range append(vendored, filepath.Join("..", "LICENSE"), filepath.Join("..", "THIRD_PARTY_LICENSES"),
		filepath.Join("..", "public", "vendor", "mermaid", "THIRD_PARTY_LICENSES"),
		filepath.Join("..", "public", "vendor", "mermaid", "COPYING.GPL-3.0")) {
		rel, _ := filepath.Rel("..", p)
		want, _ := os.ReadFile(p)
		if !strings.Contains(text, "==> "+filepath.ToSlash(rel)+" <==\n\n"+string(want)) {
			t.Errorf("%s: not printed", rel)
		}
	}
	if !strings.HasPrefix(text, "==> LICENSE <==\n\n") || !strings.Contains(text, "GNU AFFERO GENERAL PUBLIC LICENSE") {
		t.Errorf("Zonewiki's own license first: %.100q", text)
	}
	out.Reset()
	if code := licensesMain([]string{"--help"}, &out, &errs); code != 0 || !strings.Contains(out.String(), "zonewiki licenses") {
		t.Errorf("--help: %d %q", code, out.String())
	}
}
