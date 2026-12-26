package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// A save refused across stores is answered at the door as a conflict
// with the one message (pagefiles.AcrossStores), not a server error.
func TestAcrossStoresIsAConflictAtTheDoor(t *testing.T) {
	t.Parallel()
	err := pagefiles.AcrossStores(fmt.Errorf("main and dev: %w", storage.ErrAcrossStores))
	w := httptest.NewRecorder()
	pageFailed(w, httptest.NewRequest(http.MethodPost, "/save/x", nil), err)
	if body := strings.TrimSpace(w.Body.String()); w.Code != http.StatusConflict || body != err.Error() || strings.Contains(body, "dev") {
		t.Errorf("%d %q, want 409 %q", w.Code, body, err.Error())
	}
}
