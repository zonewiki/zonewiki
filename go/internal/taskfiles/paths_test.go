package taskfiles

import "testing"

// IsTaskFile: a path in the shared tasks folder or in a user's.
func TestIsTaskFile(t *testing.T) {
	t.Parallel()
	for fp, want := range map[string]bool{
		DirName + "/open.md":         true,
		"alice/" + DirName + "/x.md": true,
		"spaces/s/" + DirName + "/y": true,
		"notes/x.md":                 false,
		"my" + DirName + "/x.md":     false,
		DirName:                      false,
		"a/" + DirName + "x/y.md":    false,
	} {
		if got := IsTaskFile(fp); got != want {
			t.Errorf("IsTaskFile(%q) = %v, want %v", fp, got, want)
		}
	}
}
