//go:build faultpoints

package content

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// uploadLandingFaultCases: each landing of an upload, an import and an
// undo with an upload, made in a process whose fault point fails its
// placing at the write named (ZONE_FAULT), which is of the file at, and
// what each file must hold after it (as before: the take-back).
var uploadLandingFaultCases = map[string]struct {
	fault string
	at    string
	run   func(t *testing.T, ph shared.PagesHeld, cn *Content) (err error, want map[string]string)
}{
	"an upload over a file": {"write:1:fail", "a.png", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("old"))
		seen, _, err := cn.SeeUpload(cn.PlaceOf("main/index"), "a.png")
		if err != nil {
			t.Fatal(err)
		}
		return cn.StoreUpload(ph, access.AsUser("alice"), cn.PlaceOf("main/index"), "a.png", strings.NewReader("new"), "", seen),
			map[string]string{layouttest.Uploads(layouttest.Main, "a.png"): "old"}
	}},
	"an import": {"write:6:fail", "deck.pdf", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		_, err := cn.ImportOp(ph, access.AsUser("alice"), "main/vault", moveVaultPlan("main/vault"), moveVaultFiles, "", "")
		return err, map[string]string{layouttest.Uploads(layouttest.Main, "pic.png"): "", layouttest.Uploads(layouttest.Main, "deck.pdf"): "", "main/vault/index.md": "", "main/vault/garden.md": "", "main/vault/deep/notes.md": "", "main/index.md": "# Home\n\nWelcome.\n"}
	}},
	"an undo of a page and an upload": {"write:6:fail", "x.bin", func(t *testing.T, ph shared.PagesHeld, cn *Content) (error, map[string]string) {
		upload := layouttest.Uploads(layouttest.Own("alice"), "x.bin")
		sha := uploadLandingUndoable(t, cn, upload, []byte("one"), []byte("two"))
		_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtOf(t, cn, upload, sha), "", nil)
		return err, map[string]string{layouttest.Own("alice", "Notes.md"): "# Notes\n\ntwo\n", layouttest.Uploads(layouttest.Own("alice"), "x.bin"): "two"}
	}},
}

// Each landing of an upload, an import and an undo with an upload, its
// placing failed partway (the fault matrix's build, in a process of its
// own), leaves every file as it was before: refused, all taken back. The
// same landing without the fault changes each of those files, so none is
// looked for at a path it never had.
func TestUploadLandingFailedPartwayLeavesWhatWasThere(t *testing.T) {
	if name := os.Getenv("UPLOAD_LANDING_CASE"); name != "" {
		c := uploadLandingFaultCases[name]
		cn := importOpContent(t)
		ph := sharedtest.HoldPages(t, cn)
		err, want := c.run(t, ph, cn)
		faulted := os.Getenv("ZONE_FAULT") != ""
		if faulted != (err != nil) {
			t.Fatalf("a fault: %v, the landing's error: %v", faulted, err)
		}
		for rel, text := range want {
			if got := uploadLandingFile(t, cn, rel); (got == text) != faulted {
				t.Errorf("a fault: %v; %s holds %q, was %q", faulted, rel, got, text)
			}
		}
		return
	}
	for name, c := range uploadLandingFaultCases {
		t.Run(name, func(t *testing.T) {
			land := func(fault string) (at string) {
				cmd := exec.Command(os.Args[0], "-test.run=^TestUploadLandingFailedPartwayLeavesWhatWasThere$", "-test.count=1", "-test.v")
				cmd.Env = append(os.Environ(), "ZONE_FAULT="+fault, "UPLOAD_LANDING_CASE="+name)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Errorf("fault %q: %v\n%s", fault, err, out)
				}
				for line := range strings.Lines(string(out)) {
					if strings.HasPrefix(line, "fault point write") {
						at += line
					}
				}
				return at
			}
			if at := land(c.fault); !strings.Contains(at, c.at) {
				t.Errorf("the fault came at %q, want one at %s", at, c.at)
			}
			if at := land(""); at != "" {
				t.Errorf("a fault without one asked for: %q", at)
			}
		})
	}
}
