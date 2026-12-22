package sub

import (
	"encoding/base64"
	"net/http"
	"testing"
)

func TestProviderHeadersAreRecorded(t *testing.T) {
	cases := map[string]struct {
		header http.Header
		title  string
	}{
		"utf8 file name":  {http.Header{"Content-Disposition": {`attachment; filename*=UTF-8''%E6%9C%BA%E5%9C%BAC.yaml`}}, "机场C.yaml"},
		"plain file name": {http.Header{"Content-Disposition": {`attachment; filename="Provider B.yaml"`}}, "Provider B.yaml"},
		"plain title":     {http.Header{"Profile-Title": {" Plain Title "}}, "Plain Title"},
		"base64 title":    {http.Header{"Profile-Title": {"base64:" + base64.StdEncoding.EncodeToString([]byte("飞机A"))}}, "飞机A"},
		"bad base64":      {http.Header{"Profile-Title": {"base64:%%%"}}, "base64:%%%"},
	}
	for name, c := range cases {
		if got := profileTitle(c.header); got != c.title {
			t.Errorf("%s: title = %q, want %q", name, got, c.title)
		}
	}
	if got := profileTitle(http.Header{}); got != "" {
		t.Fatalf("no headers gave a title %q", got)
	}
	if got := homePage(http.Header{"Profile-Web-Page-Url": {"https://provider.example.org/home"}}); got != "https://provider.example.org/home" {
		t.Fatalf("home page = %q", got)
	}
	for _, bad := range []string{"", "file:///etc/passwd", "provider.example.org", "javascript:alert(1)"} {
		if got := homePage(http.Header{"Profile-Web-Page-Url": {bad}}); got != "" {
			t.Errorf("home page %q accepted as %q", bad, got)
		}
	}
	for raw, want := range map[string]int{"24": 24, " 0.5 ": 1, "0": 0, "-3": 0, "9000": 0, "soon": 0} {
		if got := updateInterval(raw); got != want {
			t.Errorf("interval %q = %d, want %d", raw, got, want)
		}
	}
}
