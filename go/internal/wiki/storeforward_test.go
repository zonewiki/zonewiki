// The store's names the wiki's tests of the store name as the wiki's; the
// store is package store since 3.3-M1, and 3.3-M3 moves these tests there.

package wiki

import (
	"zonewiki/internal/store"
)

type usageCounts = store.UsageCounts

const (
	firstFormat     = store.FirstFormat
	usageFlushEvery = store.UsageFlushEvery
)

func LoadMail(getenv func(string) string) (MailConfig, error) { return store.LoadMail(getenv) }
