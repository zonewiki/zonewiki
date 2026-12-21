// How openPlain refuses a symlink, on a system without O_NOFOLLOW.

//go:build !unix

package adopt

// noFollow: none where there is no O_NOFOLLOW; adopt refuses on such a
// system anyway (its owner row: owner_other.go).
const noFollow = 0
