//go:build faultpoints

package content

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// uploadLandingFaultCases: each landing of an upload, an import and an
// undo with an upload, made in a process whose fault point fails its
// placing at the write named (ZONE_FAULT), and what each file must hold
// after it (as before: the take-back).
var uploadLandingFaultCases = map[string]struct {
	fault string
	run   func(t *testing.T, ph shared.PagesHeld, cn *Content) (err error, want map[string]string)
}{
	"an upload over a file": {"write:1:fail", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		putFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("old"))
		seen, _, err := cn.SeeUpload(cn.PlaceOf("main/index"), "a.png")
		if err != nil {
			t.Fatal(err)
		}
		return cn.StoreUpload(ph, access.AsUser("alice"), cn.PlaceOf("main/index"), "a.png", strings.NewReader("new"), "", seen),
			map[string]string{layouttest.Uploads(layouttest.Main, "a.png"): "old"}
	}},
	"an import": {"write:6:fail", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		_, err := cn.ImportOp(ph, access.AsUser("alice"), "main/vault", moveVaultPlan("main/vault"), moveVaultFiles, "", "")
		return err, map[string]string{layouttest.Uploads(layouttest.Main, "pic.png"): "", layouttest.Uploads(layouttest.Main, "deck.pdf"): "", "main/vault/index.md": "", "main/vault/garden.md": "", "main/vault/deep/notes.md": "", "main/index.md": "# Home\n\nWelcome.\n"}
	}},
	"an undo of a page and an upload": {"write:6:fail", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
		sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
		_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, upload, sha), "", nil)
		return err, map[string]string{layouttest.Own("alice", "Notes.md"): "# Notes\n\ntwo\n", layouttest.Uploads(layouttest.Own("alice"), "x.bin"): "two"}
	}},
}

// Each landing of an upload, an import and an undo with an upload, its
// placing failed partway (the fault matrix's build, in a process of its
// own), leaves every file as it was before: refused, all taken back.
func TestUploadLandingFailedPartwayLeavesWhatWasThere(t *testing.T) {
	if name := os.Getenv("UPLOAD_LANDING_CASE"); name != "" {
		c := uploadLandingFaultCases[name]
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		err, want := c.run(t, ph, cn)
		if err == nil {
			t.Fatal("landed under the fault")
		}
		for rel, text := range want {
			if got := uploadLandingFile(t, cn, rel); got != text {
				t.Errorf("%s holds %q, was %q", rel, got, text)
			}
		}
		return
	}
	for name, c := range uploadLandingFaultCases {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestUploadLandingFailedPartwayLeavesWhatWasThere$", "-test.count=1", "-test.v")
			cmd.Env = append(os.Environ(), "ZONE_FAULT="+c.fault, "UPLOAD_LANDING_CASE="+name)
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "fault point write") {
				t.Errorf("%v\n%s", err, out)
			}
			for line := range strings.Lines(string(out)) {
				if strings.HasPrefix(line, "fault point") {
					t.Log(strings.TrimSpace(line))
				}
			}
		})
	}
}
