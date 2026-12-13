package storage

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file rewritten in place at the same size, its mtime set back, has
// another stamp (FileStamp reads the change time, which can't be set by
// hand); stat twice unchanged, the same.
func TestFileStampTellsARewriteWithItsMtimeSetBack(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := os.Stat(p); err != nil || FileStamp(again) != FileStamp(before) {
		t.Fatalf("an unchanged file: %v, %v", FileStamp(again), err)
	}
	if err := os.WriteFile(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(p)
	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("the rewrite: %v, %v", after, err)
	}
	if FileStamp(after) == FileStamp(before) {
		t.Errorf("a rewrite with its mtime set back kept the stamp %v", FileStamp(after))
	}
}

// fileStampFacts: a file's facts with no stat_t behind them, as a FileInfo
// made by hand or by another system hands them.
type fileStampFacts struct{}

func (fileStampFacts) Name() string       { return "f" }
func (fileStampFacts) Size() int64        { return 0 }
func (fileStampFacts) Mode() fs.FileMode  { return 0 }
func (fileStampFacts) ModTime() time.Time { return time.Unix(0, 0) }
func (fileStampFacts) IsDir() bool        { return false }
func (fileStampFacts) Sys() any           { return nil }

// A file whose facts are all zero, with no inode to read, still has a
// stamp that isn't the zero Stamp ("not there").
func TestFileStampIsNeverTheZeroStamp(t *testing.T) {
	t.Parallel()
	if s := FileStamp(fileStampFacts{}); s.IsZero() {
		t.Errorf("FileStamp of zero facts is the zero Stamp")
	}
}
