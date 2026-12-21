// A folder moved to a name nothing holds, on Linux: renameat2 with
// RENAME_NOREPLACE, which refuses any entry there in the same step.

package store

import "golang.org/x/sys/unix"

// renameNew: from renamed to to, refused (EEXIST) where to is taken,
// an empty folder too: nothing is ever replaced.
func renameNew(from, to string) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}
