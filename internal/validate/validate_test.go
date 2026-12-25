package validate

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	tests := []struct {
		name  string
		value string
		max   int
		want  string // "" for a valid value
	}{
		{name: "empty", value: "", max: 5},
		{name: "exactly the limit", value: "abcde", max: 5},
		{name: "characters count, not bytes", value: strings.Repeat("\u00e9", 5), max: 5},
		{name: "no limit", value: strings.Repeat("x", 100000), max: 0},
		{name: "one over the limit", value: "abcdef", max: 5, want: "title must be at most 5 characters long"},
		{name: "null character", value: "a\x00b", max: 5, want: "title must not contain a null character"},
		{name: "invalid UTF-8", value: "a\xff", max: 5, want: "title must be valid UTF-8 text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := textOf(Text("title", tt.value, tt.max)); got != tt.want {
				t.Fatalf("Text = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRequired(t *testing.T) {
	for raw, want := range map[string]string{
		" ab\n":    "", // the spaces around a text do not count
		" \t\n":    "title is required",
		" abcdef ": "title must be at most 5 characters long",
	} {
		value := raw
		if got := textOf(Required("title", &value, 5)); got != want || value != strings.TrimSpace(raw) {
			t.Errorf("Required(%q) = %q and the value %q, want %q and the trimmed text", raw, got, value, want)
		}
	}
}

func textOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
