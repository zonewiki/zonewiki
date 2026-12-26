// Package testlogtrim: the log go test keeps of the files and environment
// variables a test asked for, to know when a cached result still holds,
// without the tests' own temporary files. Go ignores what lies outside the
// module, but only after resolving every path, and the tests make millions
// of them. For the tests alone; it imports nothing of Zonewiki.
package testlogtrim

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Run is m.Run, and trims the log after it: every TestMain ends with
// os.Exit(testlogtrim.Run(m)).
func Run(m *testing.M) int {
	// Asked before the tests run: these then aren't in the log themselves.
	dir, err := os.Getwd()
	tmp := os.TempDir()
	code := m.Run()
	if f := flag.Lookup("test.testlogfile"); err == nil && f != nil && f.Value.String() != "" {
		_ = trim(f.Value.String(), tmp, dir) // the log is whole then: slower, not wrong
	}
	return code
}

// trim leaves out of the log the files opened or looked at in a folder of
// tmp that is gone. Go can't resolve such a path, so it ignores it, unless
// tmp lies in the module of the package in dir, or is relative and may: then
// nothing is trimmed. On an error the log stays as it was.
func trim(log, tmp, dir string) error {
	if in, err := inModule(tmp, dir); err != nil || in || !filepath.IsAbs(tmp) {
		return err
	}
	in, err := os.Open(log)
	if err != nil {
		return err
	}
	defer in.Close()
	part := log + ".trimmed"
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	defer os.Remove(part) // gone already once it is the log
	err = copyTrimmed(out, in, strings.TrimSuffix(tmp, "/")+"/")
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(part, log)
}

// copyTrimmed copies the log's lines but those trim leaves out; tmp ends
// with a slash.
func copyTrimmed(out io.Writer, in io.Reader, tmp string) error {
	r, w := bufio.NewReaderSize(in, 1<<16), bufio.NewWriterSize(out, 1<<16)
	gone := map[string]bool{} // by the folder's name in tmp
	for {
		line, err := r.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 {
			return w.Flush()
		}
		if err != nil {
			return err // a last line cut off, too
		}
		op, path, _ := bytes.Cut(line[:len(line)-1], []byte(" "))
		if rest, ok := bytes.CutPrefix(path, []byte(tmp)); ok && (string(op) == "open" || string(op) == "stat") {
			top, _, _ := bytes.Cut(rest, []byte("/"))
			g, asked := gone[string(top)]
			if !asked {
				_, err := os.Lstat(tmp + string(top))
				g = errors.Is(err, os.ErrNotExist)
				gone[string(top)] = g
			}
			if g {
				continue
			}
		}
		if _, err := w.Write(line); err != nil {
			return err
		}
	}
}

// inModule: whether tmp lies in the module of the package in dir, by its
// name or with links followed.
func inModule(tmp, dir string) (bool, error) {
	root := dir
	for {
		_, err := os.Stat(filepath.Join(root, "go.mod"))
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) || root == filepath.Dir(root) {
			return false, err
		}
		root = filepath.Dir(root)
	}
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return false, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	for _, t := range []string{filepath.Clean(tmp), realTmp} {
		for _, r := range []string{root, realRoot} {
			if strings.HasPrefix(t+"/", r+"/") {
				return true, nil
			}
		}
	}
	return false, nil
}
