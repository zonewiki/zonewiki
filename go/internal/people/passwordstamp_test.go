package people

import "testing"

// The stamp of a password's hash is what sessions already hold: another
// value would sign everyone out with an update. The value is one written
// out by a release before this function (web's passwordStamp).
func TestPasswordStampIsWhatSessionsHold(t *testing.T) {
	key := []byte("kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk")
	hash := "pbkdf2-sha256:600000:c2FsdA:a2V5"
	if got, want := PasswordStamp(key, hash), "WhkPHJ7jomO6GfoV"; got != want {
		t.Errorf("the stamp is %q, want %q", got, want)
	}
	if PasswordStamp(key, hash+"x") == PasswordStamp(key, hash) || PasswordStamp(key[1:], hash) == PasswordStamp(key, hash) {
		t.Error("another hash or key gives the same stamp")
	}
}
