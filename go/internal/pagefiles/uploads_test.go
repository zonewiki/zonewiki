package pagefiles

import "testing"

func TestUploadNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"a/b.png": "b.png", "..": "..", "x/": "x", ".": "", "": ""} {
		if got := BaseName(in); got != want {
			t.Errorf("BaseName(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"a.PNG": ".PNG", ".bashrc": "", "a.": ".", "a.tar.gz": ".gz", "a": ""} {
		if got := Suffix(in); got != want {
			t.Errorf("Suffix(%q) = %q", in, got)
		}
	}
	if UploadExt("image/jpeg") != ".jpg" || UploadExt("image/png") != ".png" || UploadExt("x/unknown") != ".bin" {
		t.Error("UploadExt")
	}
}
