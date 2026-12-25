package pages

import (
	"io/fs"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// importIgnoredFS: a vault that calls opened as its first file is opened,
// which is when the import's landing copies it: after every look the
// import had before.
type importIgnoredFS struct {
	fs.FS
	opened func()
}

func (f importIgnoredFS) Open(name string) (fs.File, error) {
	f.opened()
	return f.FS.Open(name)
}

func (f importIgnoredFS) Stat(name string) (fs.FileInfo, error) { return fs.Stat(f.FS, name) }

// An import never writes over a file .gitignore hides, at a page's place
// or an upload's, there before it or put there while it copies its files:
// it looks at the files, not at what git names, and each file it lands
// rests on nothing being there.
func TestAnImportKeepsAFileGitignoreHides(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a file on disk that .gitignore hides")
	for _, rel := range []string{"main/fresh/garden.md", "main/fresh/index.md", layouttest.Uploads(layouttest.Main, "pic.png")} {
		for _, meanwhile := range []bool{false, true} {
			name := rel + " before"
			if meanwhile {
				name = rel + " meanwhile"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				cn := importOpContent(t)
				accesstest.ByHand(t, cn.Access, "main/.gitignore", plaintest.TextPtr("fresh/\n*.png\n"))
				head, put := accesstest.Head(t, cn.Access), false
				hide := func() {
					if !put {
						accesstest.ByHand(t, cn.Access, rel, plaintest.TextPtr("hidden, in no version\n"))
					}
					put = true
				}
				if !meanwhile {
					hide()
				}
				_, err := cn.ImportOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "main/fresh", moveVaultPlan("main/fresh"), importIgnoredFS{moveVaultFiles, hide}, "", "")
				if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedExists && r.Kind != refusal.RefusedConflict {
					t.Errorf("the import: %v, want it refused", err)
				}
				if got, _ := accesstest.DataFile(t, cn.Access, rel); !put || got != "hidden, in no version\n" {
					t.Errorf("%s holds %q (put: %v)", rel, got, put)
				}
				if now := accesstest.Head(t, cn.Access); now != head {
					t.Error("committed")
				}
			})
		}
	}
}
