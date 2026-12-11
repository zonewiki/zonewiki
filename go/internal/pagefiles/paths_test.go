package pagefiles

import "testing"

func TestRelInside(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]string{"/w": ".", "/w/a/b.md": "a/b.md", "/w/..x/c": "..x/c"} {
		if rel, ok := RelInside("/w", p); !ok || rel != want {
			t.Errorf("RelInside(/w, %s) = %q, %v", p, rel, ok)
		}
	}
	for _, p := range []string{"/", "/x", "/w/../x", "/wiki"} {
		if _, ok := RelInside("/w", p); ok {
			t.Errorf("RelInside(/w, %s) inside", p)
		}
	}
}
