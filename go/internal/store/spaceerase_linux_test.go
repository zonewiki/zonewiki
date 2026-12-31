package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"

	"golang.org/x/sys/unix"
)

// spaceEraseUnprivileged: f run on a thread without root's right to pass
// a folder's mode, so that a folder not writable refuses in the tools
// image too, where the tests run as root.
func spaceEraseUnprivileged(t *testing.T, f func()) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	head := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var had [2]unix.CapUserData
	if err := unix.Capget(&head, &had[0]); err != nil {
		t.Fatal(err)
	}
	less := had
	less[0].Effective &^= 1<<unix.CAP_DAC_OVERRIDE | 1<<unix.CAP_DAC_READ_SEARCH
	if err := unix.Capset(&head, &less[0]); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := unix.Capset(&head, &had[0]); err != nil {
			t.Fatal(err)
		}
	}()
	f()
}

// A space's folder that can't be renamed as its parent isn't writable
// takes the deletion back.
func TestSpaceEraseTakenBackWhereNotWritable(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	must(0, os.Chmod(st.Cfg.Data, 0o500))
	t.Cleanup(func() { _ = os.Chmod(st.Cfg.Data, 0o700) })
	synced := storeSyncs(t)
	var err error
	spaceEraseUnprivileged(t, func() { err = st.EraseSpaceStore(si.ID) })
	must(0, os.Chmod(st.Cfg.Data, 0o700))
	if !slices.Contains(synced(), st.StatePath(sequencesFolder)) {
		t.Errorf("the intent's removal isn't synced: %v", synced())
	}
	if !errors.Is(err, ErrEraseTakenBack) {
		t.Fatalf("answers %v, want taken back", err)
	}
	if open, err := st.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("open %v, %v", open, err)
	}
	if err := spaceIntentLand(t, st, "dev/p.md"); err != nil {
		t.Errorf("a write in it: %v", err)
	}
}

// A deletion taken back whose removal can't be synced is none kept, nor
// one surely taken back: an answer of its own.
func TestSpaceEraseTakenBackUnsynced(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	si := spaceEraseWritten(t, st, "dev")
	must(0, os.Chmod(st.Cfg.Data, 0o500))
	t.Cleanup(func() { _ = os.Chmod(st.Cfg.Data, 0o700) })
	setAlone(t, &atomicfile.SyncFile, func(*os.File) error { return errors.New("not synced") })
	var err error
	spaceEraseUnprivileged(t, func() { err = st.EraseSpaceStore(si.ID) })
	if !errors.Is(err, ErrEraseBackUnsynced) || errors.Is(err, ErrEraseTakenBack) {
		t.Errorf("answers %v", err)
	}
	if spaceEraseThere(st.StatePath(sequencesFolder, si.ID)) || !spaceEraseThere(filepath.Join(st.Cfg.Data, "dev", "p.md")) {
		t.Error("the intent is there, or the space isn't")
	}
}

// An intent whose folder can't be synced once its file is there is taken away again:
// durably, nothing is left; its removal not synced, or not done, the answer
// is the one of a deletion that may come back, with its id.
func TestSpaceIntentUnsyncedMayStay(t *testing.T) {
	sync := atomicfile.SyncFile
	for _, c := range []string{"gone", "unsynced", "stays"} {
		atomicfile.SyncFile = sync
		st, _ := spaceEraseWiki(t)
		var dir string
		written := false
		var mu gosync.Mutex
		setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
			mu.Lock()
			defer mu.Unlock()
			there, _ := filepath.Glob(st.StatePath(sequencesFolder, "*", "intent.json"))
			if len(there) > 0 {
				if dir = filepath.Dir(there[0]); c == "stays" {
					must(0, os.Chmod(dir, 0o500))
				}
				written = true
			}
			if len(there) > 0 || written && c != "gone" {
				return errors.New("not synced")
			}
			return sync(f)
		})
		var si SpaceIntent
		var err error
		spaceEraseUnprivileged(t, func() { si, err = st.WriteSpaceIntent(spaceEraseOf("dev")) })
		if dir == "" || err == nil {
			t.Fatalf("%s: written: %v", c, err)
		}
		if c == "stays" {
			must(0, os.Chmod(dir, 0o700))
		}
		if errors.Is(err, ErrEraseBackUnsynced) != (c != "gone") || (si.ID != "") != (c != "gone") {
			t.Errorf("%s: %+v, %v", c, si, err)
		}
		if spaceEraseThere(dir) != (c == "stays") {
			t.Errorf("%s: its folder there: %v", c, spaceEraseThere(dir))
		}
	}
}

// A folder mounted below one is found (/dev has some on any Linux), as is
// one mounted itself, a tree on one mount passes, a link in it isn't followed.
func TestMountBelow(t *testing.T) {
	t.Parallel()
	mounted := false
	for _, dir := range []string{"/dev/shm", "/dev/pts", "/dev/mqueue"} {
		if same, err := SameMount(dir, "/dev"); err == nil && !same {
			mounted = true
			if err := mountBelow(dir); err == nil || !strings.Contains(err.Error(), "mounted at "+dir+",") {
				t.Errorf("%s, itself mounted: %v", dir, err)
			}
		}
	}
	if !mounted {
		t.Skip("nothing is mounted below /dev")
	}
	if err := mountBelow("/dev"); err == nil {
		t.Error("what is mounted below /dev isn't found")
	}
	dir := t.TempDir()
	must(0, os.MkdirAll(filepath.Join(dir, "a", "b"), 0o700))
	must(0, os.Symlink("/dev", filepath.Join(dir, "a", "dev")))
	if err := mountBelow(dir); err != nil {
		t.Errorf("a tree on one mount: %v", err)
	}
}

// What is mounted is asked before the intent, before the rename and
// before the bytes go: a folder that can't be looked in refuses each,
// though it is empty and could be removed.
func TestSpaceEraseAsksWhatIsMountedBelow(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"intent", "store", "bytes"} {
		t.Run(at, func(t *testing.T) {
			st, outside := spaceEraseWiki(t)
			shut := filepath.Join(st.Cfg.Data, "dev", "shut")
			must(0, os.Mkdir(shut, 0o700))
			ask := func() error { _, err := st.WriteSpaceIntent(spaceEraseOf("dev")); return err }
			id := ""
			if at != "intent" {
				id = spaceEraseWritten(t, st, "dev").ID
				names, calls := spaceEraseCalls(st, id)
				for _, name := range names[:slices.Index(names, at)] {
					must(0, calls[name]())
				}
				ask = calls[at]
			}
			if at == "bytes" {
				shut = st.StatePath(sequencesFolder, id, erasedSpaceDir, "shut")
			}
			must(0, os.Chmod(shut, 0))
			t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
			var err error
			spaceEraseUnprivileged(t, func() { err = ask() })
			if err == nil || !spaceEraseThere(filepath.Join(filepath.Dir(shut), "p.md")) {
				t.Fatalf("answers %v, want refused and all kept", err)
			}
			if es, _ := os.ReadDir(st.StatePath(sequencesFolder)); len(es) != min(1, len(id)) {
				t.Errorf("the sequences hold %v", es)
			}
			must(0, os.Chmod(shut, 0o700))
			if id != "" {
				spaceEraseFinish(t, st, id)
				spaceEraseAllGone(t, st, outside)
			}
		})
	}
}

// A folder that can't be all deleted keeps the intent; run again once it
// can, it goes.
func TestSpaceEraseBytesNotDeletable(t *testing.T) {
	t.Parallel()
	st, outside := spaceEraseWiki(t)
	if _, err := madeLand(t, st, "dev/sub/q.md", "# q\n"); err != nil {
		t.Fatal(err)
	}
	si := spaceEraseWritten(t, st, "dev")
	names, calls := spaceEraseCalls(st, si.ID)
	for _, name := range names[:slices.Index(names, "bytes")] {
		must(0, calls[name]())
	}
	sub := st.StatePath(sequencesFolder, si.ID, erasedSpaceDir, "sub")
	must(0, os.Chmod(sub, 0o500))
	t.Cleanup(func() { _ = os.Chmod(sub, 0o700) })
	var bytes, remove error
	spaceEraseUnprivileged(t, func() { bytes, remove = calls["bytes"](), calls["remove"]() })
	if bytes == nil || remove == nil || !spaceEraseThere(sub) {
		t.Errorf("deleting answers %v, removing the intent %v", bytes, remove)
	}
	if err := spaceIntentLand(t, st, "dev/p.md"); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("a write in it answers %v", err)
	}
	must(0, os.Chmod(sub, 0o700))
	spaceEraseFinish(t, st, si.ID)
	spaceEraseAllGone(t, st, outside)
}

// A mount above a space's folder, or above Zonewiki's own, is refused by
// its name before anything is written, never as a rename that fails; the
// wiki's own mount, and a folder not there yet, are none. Refused too where it
// can't be told.
func TestSpaceEraseNamesAMountAbove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := mountAbove("/", "/proc/self"); err == nil || !strings.Contains(err.Error(), "mounted at /proc,") {
		t.Errorf("below another mount: %v", err)
	}
	must(0, os.MkdirAll(filepath.Join(dir, "~", "alice"), 0o700))
	if err := mountAbove(dir, filepath.Join(dir, "~", "alice"), filepath.Join(dir, ".zone", "sequences"), dir); err != nil {
		t.Errorf("one mount: %v", err)
	}
	must(0, os.WriteFile(filepath.Join(dir, "file"), nil, 0o600))
	if err := mountAbove(dir, filepath.Join(dir, "file", "below")); err == nil || !strings.Contains(err.Error(), "can't be told") {
		t.Errorf("a folder that can't be looked at: %v; want refused", err)
	}
}

// An intent taken back whose folder stays, emptied: that folder is synced,
// as the intent's own entry went from it, not the one above alone.
func TestSpaceIntentTakenBackSyncsTheFolderItWentFrom(t *testing.T) {
	st, _ := spaceEraseWiki(t)
	sync, top := atomicfile.SyncFile, st.StatePath(sequencesFolder)
	var failed string
	var synced []string
	var mu gosync.Mutex
	setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		if there, _ := filepath.Glob(filepath.Join(top, "*", "intent.json")); len(there) > 0 {
			failed = filepath.Dir(there[0])
			must(0, os.Chmod(top, 0o500))
			return errors.New("not synced")
		}
		if failed != "" {
			synced = append(synced, f.Name())
		}
		return sync(f)
	})
	var err error
	spaceEraseUnprivileged(t, func() { _, err = st.WriteSpaceIntent(spaceEraseOf("dev")) })
	must(0, os.Chmod(top, 0o700))
	if err == nil || errors.Is(err, ErrEraseBackUnsynced) || !spaceEraseThere(failed) {
		t.Fatalf("%q there %v: %v", failed, spaceEraseThere(failed), err)
	}
	if !slices.Contains(synced, failed) {
		t.Errorf("synced once it was removed: %q, not %s", synced, failed)
	}
}
