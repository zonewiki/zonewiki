// Package sharedtest holds the page writes' lock for a test. A test file
// can't be imported, so this is a package; it imports of Zonewiki only shared.
// Only tests may import it, and the guards name which packages' tests.
package sharedtest

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/shared"
)

// holdWait: how long HoldPages waits for the lock, and its cleanup for
// the lock to be let go, before it fails the test rather than hang it.
var holdWait = 10 * time.Second

// pagesLocker: what takes the page writes' lock: a Shared, or a layer
// that embeds one (a test's content, tasks or spaces), so that a test
// hands its layer without naming the layer's field.
type pagesLocker interface {
	WithPagesLocked(do func(ph shared.PagesHeld))
}

// HoldPages takes the page writes' lock of sh and holds it until the
// test's cleanup, for a test that calls a layer's write itself, as a door
// would under the lock. A goroutine waits inside WithPagesLocked until the
// cleanup; the cleanup returns once it has left, so the lock is free
// after. Don't use it twice on one Shared, nor in a test that also drives
// a door or the wiki's start: they take the lock themselves, and it isn't
// reentrant. When the lock is held before it, HoldPages fails the test
// after holdWait; a door called after it hangs the test. A cleanup
// registered after HoldPages runs with the lock still held.
func HoldPages(t testing.TB, sh pagesLocker) shared.PagesHeld {
	t.Helper()
	held := make(chan shared.PagesHeld, 1)
	leave, left := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(left)
		sh.WithPagesLocked(func(ph shared.PagesHeld) {
			held <- ph
			<-leave
		})
	}()
	t.Cleanup(func() {
		close(leave)
		select {
		case <-left:
		case <-time.After(holdWait):
			t.Errorf("the page writes' lock still held %v after the test", holdWait)
		}
	})
	select {
	case ph := <-held:
		return ph
	case <-time.After(holdWait):
		t.Fatalf("the page writes' lock not free after %v: held already, by HoldPages or a door", holdWait)
		return shared.PagesHeld{}
	}
}

// EveryTakerRefuses calls each exported method of layer that takes a
// shared.PagesHeld (CheckHeld aside), with theirs (another wiki's value,
// from HoldPages of another) for it and the zero value for every other
// parameter, and fails the test for each that doesn't refuse it at once:
// its error, or the error it panics with where it returns none, must start
// with CheckHeld's refusal under its own name ("<its name>: called
// without this wiki's page lock"), not another check's or another error
// with its name. It fails too for each that changed a file under folder,
// the layer's wiki (its pages, its history, Zonewiki's own folder in it).
// What this can't see: a check after a read, or after a write that empty
// arguments don't reach; a second PagesHeld left unchecked; a plain
// function or a func value that takes one; an exported method of a type no
// test hands to it, such as mcp's Tools (TestNamedOnlyWhereListed keeps
// PagesHeld out of the packages beside the layers and the doors). Returns
// how many it called, for the test to ask that it found its layer's.
func EveryTakerRefuses(t testing.TB, layer any, folder string, theirs shared.PagesHeld) int {
	t.Helper()
	before := sharedtestFiles(t, folder)
	v, held := reflect.ValueOf(layer), reflect.TypeFor[shared.PagesHeld]()
	called := 0
	for i := range v.NumMethod() {
		name, m := v.Type().Method(i).Name, v.Method(i)
		args, takes := make([]reflect.Value, m.Type().NumIn()), false
		for j := range args {
			args[j] = reflect.Zero(m.Type().In(j))
			if m.Type().In(j) == held {
				args[j], takes = reflect.ValueOf(theirs), true
			}
		}
		if !takes || name == "CheckHeld" {
			continue
		}
		called++
		if err := sharedtestRefusal(m, args); err == nil || !strings.HasPrefix(err.Error(), name+": called without this wiki's page lock") {
			t.Errorf("%s under another wiki's page lock: not refused by its own first check: %v", name, err)
		}
		if after := sharedtestFiles(t, folder); !maps.Equal(after, before) {
			t.Errorf("%s under another wiki's page lock: changed the wiki's files or history before it refused: check the lock first", name)
			before = after
		}
	}
	return called
}

// sharedtestFiles: what every file under folder holds, by path; a folder
// with none fails the test, which would compare nothing.
func sharedtestFiles(t testing.TB, folder string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = string(b)
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("the wiki's files under %q can't be compared: %d read, %v", folder, len(files), err)
	}
	return files
}

// sharedtestRefusal: the error m called with args returns last, or panics
// with.
func sharedtestRefusal(m reflect.Value, args []reflect.Value) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err, _ = p.(error)
		}
	}()
	call := m.Call
	if m.Type().IsVariadic() {
		call = m.CallSlice
	}
	out := call(args)
	if len(out) == 0 {
		return nil
	}
	err, _ = out[len(out)-1].Interface().(error)
	return err
}
