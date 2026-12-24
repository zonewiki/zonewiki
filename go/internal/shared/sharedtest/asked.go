package sharedtest

import (
	"errors"
	"testing"
	"zonewiki/internal/shared"
)

// DigestOf: the digest of the question err asks; "" where err asks nothing.
func DigestOf(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// AskDigest: the digest of the question err asks (an AskError: a move to
// another space), as an operation is given its yes; fails where err asks
// nothing.
func AskDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

// ConfirmOf: the yes to the question err asks of a move to the name to, as a
// door sends it back; fails where err asks nothing.
func ConfirmOf(t *testing.T, err error, to string) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Confirm(to)
}
