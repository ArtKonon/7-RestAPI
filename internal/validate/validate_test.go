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
		want  string // the start of the error, or "" for a valid value
	}{
		{name: "empty", value: "", max: 5},
		{name: "exactly the limit", value: "abcde", max: 5},
		{name: "characters count, not bytes", value: strings.Repeat("\u00e9", 5), max: 5},
		{name: "no limit", value: strings.Repeat("x", 100000), max: 0},
		{name: "one over the limit", value: "abcdef", max: 5, want: "must be at most 5 characters"},
		{name: "null character", value: "a\x00b", max: 5, want: "must not contain a null"},
		{name: "invalid UTF-8", value: "a\xff", max: 5, want: "must be valid UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Text(tt.value, tt.max)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Text = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Fatalf("Text = %v, want an error that starts with %q", err, tt.want)
			}
		})
	}
}

func TestYear(t *testing.T) {
	for year, valid := range map[int]bool{MinYear: true, 1999: true, MaxYear: true, 0: false, -1: false, MaxYear + 1: false, 99999999999: false} {
		if err := Year(year); (err == nil) != valid {
			t.Errorf("Year(%d) = %v, want valid = %v", year, err, valid)
		}
	}
}
