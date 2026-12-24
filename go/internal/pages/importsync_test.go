package pages

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
)

// importSyncPlan: vaultPlan with n more pages, the import that
// importSync's tests make with ZONE_SYNC on.
func importSyncPlan(n int) *mdimport.Plan {
	plan := moveVaultPlan("main/bulk")
	for i := range n {
		plan.Pages = append(plan.Pages, mdimport.Page{Slug: fmt.Sprintf("main/bulk/p%02d", i), Text: fmt.Sprintf("# Page %d\n\nWords of page %d.\n", i, i)})
	}
	return plan
}

// importSyncTargets: the files under their final names that plan writes,
// with what each holds.
func importSyncTargets(cn *Pages, plan *mdimport.Plan) map[string]string {
	targets := map[string]string{}
	for _, p := range append(plan.Pages, plan.Index) {
		targets[filepath.Join(cn.Cfg.Data, filepath.FromSlash(p.Slug)+".md")] = p.Text
	}
	for _, f := range plan.Files {
		targets[filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), f.Name)] = string(moveVaultFiles[f.Src].Data)
	}
	return targets
}

// An import with ZONE_SYNC on syncs every file it writes, its pages and
// its uploads, in their temp files, the pages all before the first page
// is under its name, the uploads before the first upload (two batches: the
// uploads are named before the pages are written), more than one at a
// time: not a sync's wait per file. Not parallel: it swaps
// atomicfile.SyncFile.
func TestAnImportSyncsItsFilesAsOneBatch(t *testing.T) {
	storeOnDiskOnly(t, "fsync of files on disk")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.Cfg.Sync = true
	plan := importSyncPlan(12)
	targets := importSyncTargets(cn, plan)
	var mu sync.Mutex
	synced, named := map[string]bool{}, []string{}
	inFlight, most := 0, 0
	was := atomicfile.SyncFile
	plaintest.Set(t, &atomicfile.SyncFile, func(f *os.File) error {
		if f == nil {
			return was(f)
		}
		target := filepath.Join(filepath.Dir(f.Name()), strings.TrimPrefix(filepath.Base(f.Name()), "."))
		target = target[:max(strings.LastIndex(target, ".tmp-"), 0)]
		if _, ours := targets[target]; !ours {
			return was(f)
		}
		mu.Lock()
		synced[target] = true
		for p := range targets {
			if _, err := os.Lstat(p); err == nil && filepath.Ext(p) == filepath.Ext(target) {
				named = append(named, filepath.Base(p))
			}
		}
		inFlight++
		most = max(most, inFlight)
		mu.Unlock()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			mu.Lock()
			two := most > 1
			mu.Unlock()
			if two {
				break
			}
		}
		defer func() { mu.Lock(); inFlight--; mu.Unlock() }()
		return was(f)
	})
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/bulk", plan, moveVaultFiles, "Bulk", ""); err != nil {
		t.Fatal(err)
	}
	for p := range targets {
		if !synced[p] {
			t.Errorf("%s: never synced in its temp file", p)
		}
	}
	if len(named) > 0 {
		t.Errorf("synced while %d of the import's files were under their names already (%v…): not one batch", len(named), named[0])
	}
	if most < 2 {
		t.Errorf("at most %d sync at a time: one wait per file", most)
	}
}

// A sync that fails in the middle of an import (a full disk, a failing
// disk) fails it, and leaves no file under its final name cut off or
// empty, and no temp file: each file there holds all of its text. Not
// parallel: it swaps atomicfile.SyncFile.
func TestAFailedSyncInAnImportLeavesNoFileCutOff(t *testing.T) {
	storeOnDiskOnly(t, "fsync of files on disk")
	for _, nth := range []int{1, 2, 7, 15} {
		t.Run(fmt.Sprint(nth), func(t *testing.T) {
			cn := importOpContent(t)
			ph := sharedtest.HoldPages(t, cn)
			cn.Cfg.Sync = true
			plan := importSyncPlan(12)
			targets := importSyncTargets(cn, plan)
			var mu sync.Mutex
			seen := 0
			was := atomicfile.SyncFile
			plaintest.Set(t, &atomicfile.SyncFile, func(f *os.File) error {
				if f != nil && strings.Contains(filepath.Base(f.Name()), ".tmp-") {
					mu.Lock()
					seen++
					fail := seen == nth
					mu.Unlock()
					if fail {
						return errors.New("the disk refuses")
					}
				}
				return was(f)
			})
			if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/bulk", plan, moveVaultFiles, "Bulk", ""); err == nil {
				t.Fatal("the import didn't fail")
			}
			for p, text := range targets {
				if b, err := os.ReadFile(p); err == nil && string(b) != text {
					t.Errorf("%s holds %q, not its text", p, b)
				}
			}
			_ = filepath.WalkDir(cn.Cfg.Data, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.Name() == ".git" {
					return filepath.SkipDir
				}
				if err == nil && strings.Contains(d.Name(), ".tmp-") {
					t.Errorf("a temp file left: %s", p)
				}
				return nil
			})
		})
	}
}
