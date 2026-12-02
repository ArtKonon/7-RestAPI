package model

import "testing"

func TestBookAuthorNames(t *testing.T) {
	tests := []struct {
		name    string
		authors []Author
		want    string
	}{
		{name: "no authors", authors: nil, want: ""},
		{name: "one author", authors: []Author{{FullName: "Brian Kernighan"}}, want: "Brian Kernighan"},
		{name: "two authors", authors: []Author{{FullName: "Alan Donovan"}, {FullName: "Brian Kernighan"}}, want: "Alan Donovan, Brian Kernighan"},
		{name: "blank names are skipped", authors: []Author{{FullName: " "}, {FullName: " Mary Shelley "}}, want: "Mary Shelley"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (Book{Authors: tt.authors}).AuthorNames(); got != tt.want {
				t.Fatalf("AuthorNames() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStatusAndRoleValidation(t *testing.T) {
	tests := []struct {
		name  string
		check func(string) bool
		value string
		want  bool
	}{
		{name: "book available", check: IsValidBookStatus, value: BookStatusAvailable, want: true},
		{name: "book checked out", check: IsValidBookStatus, value: BookStatusCheckedOut, want: true},
		{name: "book archived", check: IsValidBookStatus, value: BookStatusArchived, want: true},
		{name: "book unknown", check: IsValidBookStatus, value: "lost", want: false},
		{name: "copy damaged", check: IsValidCopyStatus, value: CopyStatusDamaged, want: true},
		{name: "copy unknown", check: IsValidCopyStatus, value: "broken", want: false},
		{name: "role librarian", check: IsValidRole, value: RoleLibrarian, want: true},
		{name: "role unknown", check: IsValidRole, value: "boss", want: false},
		{name: "role is case sensitive", check: IsValidRole, value: "Admin", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.check(tt.value); got != tt.want {
				t.Fatalf("check(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}
