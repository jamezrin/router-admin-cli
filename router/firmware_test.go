package router

import (
	"strings"
	"testing"
)

func TestFirmwareCheckFile(t *testing.T) {
	w := Firmware{Model: "RT-100v6", MaxUpload: 30}
	for name, tc := range map[string]struct{ file, content, want string }{
		"right":       {"new.bin", "header rt100V6 data", ""},
		"with dash":   {"new.BIN", "header RT-100v6", ""},
		"empty":       {"new.bin", "", "empty"},
		"too large":   {"new.bin", strings.Repeat("RT-100v6", 4), "takes up to 30"},
		"other name":  {"new.zip", "RT-100v6", ".bin"},
		"other model": {"new.bin", "RT-200v6", "another router"},
	} {
		err := w.CheckFile(File{Name: tc.file, Size: int64(len(tc.content)), ReadSeeker: strings.NewReader(tc.content)})
		if (err == nil) != (tc.want == "") || (err != nil && !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}
