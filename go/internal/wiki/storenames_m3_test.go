// The store's names that 3.3-M3's test files, still unchanged on 3.3-M2's
// branch, name the wiki's way. M3 writes them as store.X: the join of
// 3.3-M2 and 3.3-M3 deletes this file.

package wiki

import "zonewiki/internal/store"

const (
	spacesFormat = store.SpacesFormat
	SpoolMax     = store.SpoolMax
)

func SecretKey(dataDir string) []byte { return store.SecretKey(dataDir) }
