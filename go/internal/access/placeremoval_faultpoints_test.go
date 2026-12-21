//go:build faultpoints

package access

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A place's folder removal that fails at its third file, as it is set
// aside (the fault point of the matrix's build, ZONE_FAULT=write:3:fail,
// in a process of its own, whose start reads it), leaves the folder as it
// was: the two removed before are taken back, nothing is committed, the
// error says nothing was deleted (F10 of the B6.2 design: before, two
// gone, uncommitted, and the caller told nothing was deleted). The child's
// side is placeRemovalUnderFault, in a file every system builds.
func TestAPlaceFolderRemovalStoppedPartWayLeavesItWhole(t *testing.T) {
	if dir := os.Getenv("PLACE_REMOVAL_DIR"); dir != "" {
		placeRemovalUnderFault(t, dir)
		return
	}
	ac := movedGitOpsAccess(t)
	files := []string{"a.md", "b.txt", "c/d.pdf", "_x/e.pdf", "f.md"}
	for _, f := range files {
		putTestFile(t, ac, "garden/"+f, "kept "+f)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "files"}} {
		if out, err := placeRemovalGit(ac, args...); err != nil {
			t.Fatalf("git %s: %v %s", args[0], err, out)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAPlaceFolderRemovalStoppedPartWayLeavesItWhole$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "ZONE_FAULT=write:3:fail", "PLACE_REMOVAL_DIR="+ac.Cfg.Data)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "fault point write 3 (\""+filepath.Join(ac.Cfg.Data, ".zone", "aside")) {
		t.Fatalf("not failed at the third removal: %v\n%s", err, out)
	}
	for _, f := range append(files, "beds.md") {
		if b, err := os.ReadFile(filepath.Join(ac.Cfg.Data, "garden", filepath.FromSlash(f))); err != nil || f != "beds.md" && string(b) != "kept "+f {
			t.Errorf("%s: %q, %v", f, b, err)
		}
	}
	if out, err := placeRemovalGit(ac, "status", "--porcelain"); err != nil || len(out) != 0 {
		t.Errorf("git status: %q %v", out, err)
	}
}

// placeRemovalGit: git run in garden's repository (the store's folder).
func placeRemovalGit(ac *Access, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-C", filepath.Join(ac.Cfg.Data, "garden")}, args...)...)
	return cmd.CombinedOutput()
}
