package textmerge

import (
	"os"
	"testing"

	"zonewiki/internal/testlogtrim"
)

func TestMain(m *testing.M) {
	os.Exit(testlogtrim.Run(m))
}
