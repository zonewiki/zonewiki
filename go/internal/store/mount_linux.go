// Whether two paths are on one mount, so that a rename between them can't
// fail with EXDEV (another file system, or a bind mount of the same one)
// or EBUSY (a mount point): their mount ids and devices, by statx.

package store

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// SameMount: the entries a and b (a link itself, not what it links to; a
// mount point the file system mounted there) on one mount of one file
// system: the same mount id, and the same device (a btrfs subvolume shares
// its mount but not its device, and a rename across it fails too). An
// error where either can't be looked at or its mount id can't be told.
// Open to adopt, whose temp folder is to be on the mount of the space's
// place.
//
//zone:door adopt
func SameMount(a, b string) (bool, error) {
	ma, err := mountOf(a)
	if err != nil {
		return false, err
	}
	mb, err := mountOf(b)
	if err != nil {
		return false, err
	}
	return ma == mb, nil
}

// mount: what tells a mount apart: its id and the device it is of.
type mount struct{ id, major, minor uint64 }

// mountOf: the mount of the entry at path, by statx.
func mountOf(path string) (mount, error) {
	var stx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW|unix.AT_STATX_SYNC_AS_STAT, unix.STATX_MNT_ID, &stx); err != nil {
		return mount{}, &os.PathError{Op: "statx", Path: path, Err: err}
	}
	return mountFrom(path, &stx)
}

// mountFrom: the mount statx told in stx, an error where its mask lacks
// the mount id (a kernel before 5.8): unknown, never "the same".
func mountFrom(path string, stx *unix.Statx_t) (mount, error) {
	if stx.Mask&unix.STATX_MNT_ID == 0 {
		return mount{}, &os.PathError{Op: "statx", Path: path, Err: errors.New("no mount id told")}
	}
	return mount{stx.Mnt_id, uint64(stx.Dev_major), uint64(stx.Dev_minor)}, nil
}
