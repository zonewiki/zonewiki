package people

import (
	"fmt"
	"maps"
	"strings"
	"testing"
)

// A group's id counts only as Zonewiki writes it and in one section alone:
// any other is no id, never an error (a copied line shuts no one out), and
// warned of by its line, but an absent or empty one, as every group has that
// was made before ids. The warning doesn't quote what the line says.
func TestAGroupsIDAsTheFileSaysIt(t *testing.T) {
	t.Parallel()
	const one, two = "9f2c41d07ab35e68", "00c0ffee00c0ffee"
	for name, c := range map[string]struct {
		dev, ops string // the lines of their sections
		ids      map[string]string
		warned   []string // the line and group of each warning
	}{
		"each its own":    {"id = " + one, "id = " + two, map[string]string{"dev": one, "ops": two}, nil},
		"absent":          {"owners = ann", "id = " + two, map[string]string{"ops": two}, nil},
		"empty":           {"id =", "id =", nil, nil},
		"malformed":       {"id = pasted-word", "id = " + two, map[string]string{"ops": two}, []string{"line 2: [group dev]"}},
		"too long":        {"id = " + one + "0", "", nil, []string{"line 2: [group dev]"}},
		"upper case":      {"id = " + strings.ToUpper(one), "id = " + one, map[string]string{"ops": one}, []string{"line 2: [group dev]"}},
		"in two sections": {"id = " + one, "id = " + one, nil, []string{"line 2: [group dev]", "line 4: [group ops]"}},
	} {
		f, err := ParseConfig(fmt.Sprintf("[group dev]\n%s\n[group ops]\n%s\n[group all]\nincludes = dev, ops\n", c.dev, c.ops))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s, err := LoadSettings(f)
		if err != nil {
			t.Errorf("%s: refused: %v", name, err)
			continue
		}
		if !maps.Equal(s.GroupIDs, c.ids) {
			t.Errorf("%s: ids %v, want %v", name, s.GroupIDs, c.ids)
		}
		lines := GroupIDLines(s)
		if len(lines) != len(c.warned) {
			t.Errorf("%s: warnings %q, want %d", name, lines, len(c.warned))
			continue
		}
		for i, line := range lines {
			if !strings.Contains(line, c.warned[i]) || strings.Contains(line, "pasted-word") || strings.Contains(line, one) {
				t.Errorf("%s: warning %q, want one of %q that quotes no value", name, line, c.warned[i])
			}
		}
	}
}
