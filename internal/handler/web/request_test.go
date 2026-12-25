package web

import "testing"

// The pages themselves are tested in internal/app, on the real router and database.

func TestSafeNextAcceptsOnlyLocalPaths(t *testing.T) {
	tests := map[string]string{
		"/books/new":              "/books/new",
		"/books?q=go":             "/books?q=go",
		"":                        "",
		"books":                   "",
		"//evil.example":          "",
		`/\evil.example`:          "",
		`/./\evil.example`:        "",
		`/a/../\evil.example`:     "",
		`/books\..\evil.example`:  "",
		"https://evil.example/":   "",
		"javascript:alert(1)":     "",
		"/%zz":                    "",
		"/authors/Jane%20Austen/": "/authors/Jane%20Austen/",
	}
	for raw, want := range tests {
		if got := safeNext(raw); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", raw, got, want)
		}
	}
}

// PostgreSQL rejects a null character and invalid UTF-8 with an error, so the search
// must not pass them on. Spaces around the text would hide every match.
func TestSearchTextIsCleaned(t *testing.T) {
	for _, text := range []string{"du\x00ne", "du\xffne", " dune "} {
		if got := cleanSearch(text); got != "dune" {
			t.Errorf("cleanSearch(%q) = %q, want %q", text, got, "dune")
		}
	}
}
