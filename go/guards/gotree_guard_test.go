package guards

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
)

// The guards name every file by its path from go/ (main.go,
// internal/pages/pages.go, ../run.sh), in their lists as in what they say.
// They reach files through the functions here alone, which put goTree in
// front of such a path and take it off what they find.

// goTree: go/ from the folder the guards run in.
const goTree = ".."

// globGo: filepath.Glob under go/.
func globGo(pattern string) ([]string, error) {
	names, err := filepath.Glob(filepath.Join(goTree, pattern))
	for i, name := range names {
		if names[i], err = filepath.Rel(goTree, name); err != nil {
			return nil, err
		}
	}
	return names, err
}

// walkGo: filepath.WalkDir from the folder dir of go/ ("." for all of it).
func walkGo(dir string, fn fs.WalkDirFunc) error {
	return filepath.WalkDir(filepath.Join(goTree, dir), func(p string, d fs.DirEntry, err error) error {
		name, relErr := filepath.Rel(goTree, p)
		if relErr != nil {
			return relErr
		}
		return fn(name, d, err)
	})
}

// readGo: os.ReadFile of a file by its path from go/.
func readGo(name string) ([]byte, error) { return os.ReadFile(filepath.Join(goTree, name)) }

// parseGo: parser.ParseFile of a file by its path from go/, which its
// positions say too.
func parseGo(fset *token.FileSet, name string, mode parser.Mode) (*ast.File, error) {
	src, err := readGo(name)
	if err != nil {
		return nil, err
	}
	return parser.ParseFile(fset, name, src, mode)
}

// matchGo: whether go build, as ctx has it, takes the file base of the
// folder dir of go/.
func matchGo(ctx *build.Context, dir, base string) (bool, error) {
	return ctx.MatchFile(filepath.Join(goTree, dir), base)
}
