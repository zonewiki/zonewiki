package gitstore

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"

	"zonewiki/internal/storage"
)

// Only ENOTDIR on the way reads as "not there": any other error of the
// file system stays an error, so a page that couldn't be looked at is
// never written over as absent.
func TestOnlyAFileOnTheWayReadsAsNoPage(t *testing.T) {
	way := &fs.PathError{Op: "stat", Path: "a/b", Err: syscall.ENOTDIR}
	if err := throughAFile("a/b", way); !errors.Is(err, storage.ErrNotExist) {
		t.Fatalf("ENOTDIR: %v, want ErrNotExist", err)
	}
	for _, e := range []error{syscall.EACCES, syscall.EIO, syscall.ENAMETOOLONG, syscall.ELOOP} {
		err := throughAFile("a/b", &fs.PathError{Op: "stat", Path: "a/b", Err: e})
		if errors.Is(err, storage.ErrNotExist) {
			t.Fatalf("%v read as not there", e)
		}
		if !errors.Is(err, e) {
			t.Fatalf("%v lost: %v", e, err)
		}
	}
}
