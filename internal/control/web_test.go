package control

import "testing"

func TestStaticContentType(t *testing.T) {
	cases := []struct {
		name     string
		filePath string
		want     string
	}{
		{name: "html", filePath: "index.html", want: "text/html; charset=utf-8"},
		{name: "svg icon", filePath: "favicon.svg", want: "image/svg+xml"},
		{name: "png icon", filePath: "favicon-32x32.png", want: "image/png"},
		{name: "ico icon", filePath: "favicon.ico", want: "image/x-icon"},
		{name: "web manifest", filePath: "site.webmanifest", want: "application/manifest+json"},
		{name: "uppercase web manifest", filePath: "site.WEBMANIFEST", want: "application/manifest+json"},
		{name: "no extension", filePath: "orbit-console", want: "text/html; charset=utf-8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := staticContentType(tc.filePath); got != tc.want {
				t.Fatalf("staticContentType(%q) = %q, want %q", tc.filePath, got, tc.want)
			}
		})
	}
}
