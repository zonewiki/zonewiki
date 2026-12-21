// A folder moved to a name nothing holds, on a system without
// renameat2 here: os.Rename, which refuses a folder there (looked at
// first: one made empty in the moment between is replaced, nothing in
// it), and the kernel one that isn't empty.

//go:build !linux

package store

import "os"

// renameNew: from renamed to to, never over an entry that holds
// anything.
func renameNew(from, to string) error { return os.Rename(from, to) }
