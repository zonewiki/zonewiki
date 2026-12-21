// Whose a file is, on a system that doesn't say it: never known, so the
// owner row refuses (adopt is not supported there).

//go:build !unix

package adopt

import "io/fs"

// ownerOf: not known on this system.
func ownerOf(fs.FileInfo) (int, bool) { return 0, false }
