package model

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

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

// record is a pointer to one of the records that a client can write.
type record interface{ Normalize() error }

func TestNormalizeCleansTheTexts(t *testing.T) {
	tests := []struct{ record, want record }{
		{
			&Book{
				Title: " Dune ", ISBN: "\t9780441172719\n", Category: Category{Name: " Fiction "},
				Authors: []Author{{FullName: " Frank Herbert\r"}, {ID: 7}}, Description: new(" As typed. "),
			},
			&Book{
				Title: "Dune", ISBN: "9780441172719", Category: Category{Name: "Fiction"},
				Authors: []Author{{FullName: "Frank Herbert"}, {ID: 7}}, Description: new(" As typed. "),
				Status: BookStatusAvailable,
			},
		},
		{&Author{FullName: " Ann ", Bio: new("  A poet.\n")}, &Author{FullName: "Ann", Bio: new("A poet.")}},
		{&Author{FullName: "Ann", Bio: new(" \n")}, &Author{FullName: "Ann"}},
		{&Category{Name: " Drama "}, &Category{Name: "Drama"}},
		{&Copy{InventoryNo: " INV-1 ", Status: " lost "}, &Copy{InventoryNo: "INV-1", Status: CopyStatusLost}},
	}
	for _, tt := range tests {
		if err := tt.record.Normalize(); err != nil || !reflect.DeepEqual(tt.record, tt.want) {
			t.Errorf("got %+v, %v; want %+v", tt.record, err, tt.want)
		}
	}
}

// The API and the web forms show these texts as they are.
func TestNormalizeRules(t *testing.T) {
	const (
		priceRule = "price must be a number from 0 to 99999999.99"
		yearRule  = "published year must be from 1 to 9999"
	)
	// long returns n characters of two bytes each: the limits count characters.
	long := func(n int) string { return strings.Repeat("\u00e9", n) }
	// book returns a valid book with one change.
	book := func(change func(*Book)) *Book {
		b := &Book{Title: "Dune", ISBN: "1", CategoryID: 1, Authors: []Author{{ID: 1}}, Status: BookStatusArchived}
		change(b)
		return b
	}
	tests := []struct {
		want   string // "" for a valid record
		record record
	}{
		{"title is required", book(func(b *Book) { b.Title = " \t" })},
		{"", book(func(b *Book) { b.Title = long(255) })},
		{"title must be at most 255 characters long", book(func(b *Book) { b.Title = long(256) })},
		{"title must not contain a null character", book(func(b *Book) { b.Title = "a\x00b" })},
		{"title must be valid UTF-8 text", book(func(b *Book) { b.Title = "a\xff" })},
		{"ISBN is required", book(func(b *Book) { b.ISBN = "" })},
		{"", book(func(b *Book) { b.ISBN = long(64) })},
		{"ISBN must be at most 64 characters long", book(func(b *Book) { b.ISBN = long(65) })},
		{"category is required", book(func(b *Book) { b.CategoryID, b.Category.Name = 0, " " })},
		{"category must be at most 255 characters long", book(func(b *Book) { b.CategoryID, b.Category.Name = 0, long(256) })},
		{"author is required", book(func(b *Book) { b.Authors = nil })},
		{"author is required", book(func(b *Book) { b.Authors = []Author{{ID: 1}, {FullName: " "}} })},
		{"author must be at most 255 characters long", book(func(b *Book) { b.Authors = []Author{{FullName: long(256)}} })},
		{"", book(func(b *Book) { b.Authors = slices.Repeat([]Author{{ID: 1}}, 100) })},
		{"a book can have at most 100 authors", book(func(b *Book) { b.Authors = slices.Repeat([]Author{{ID: 1}}, 101) })},
		{"", book(func(b *Book) { b.Price = new(0.0) })},
		{"", book(func(b *Book) { b.Price = new(99999999.99) })},
		{priceRule, book(func(b *Book) { b.Price = new(-0.01) })},
		{priceRule, book(func(b *Book) { b.Price = new(100000000.0) })},
		{priceRule, book(func(b *Book) { b.Price = new(math.NaN()) })},
		{priceRule, book(func(b *Book) { b.Price = new(math.Inf(1)) })},
		{"", book(func(b *Book) { b.PublishedYear = new(1) })},
		{"", book(func(b *Book) { b.PublishedYear = new(9999) })},
		{yearRule, book(func(b *Book) { b.PublishedYear = new(0) })},
		{yearRule, book(func(b *Book) { b.PublishedYear = new(10000) })},
		{"", book(func(b *Book) { b.Description = new(long(1000)) })},
		{"description must not contain a null character", book(func(b *Book) { b.Description = new("a\x00b") })},

		{"name is required", &Author{FullName: " "}},
		{"name must be at most 255 characters long", &Author{FullName: long(256)}},
		{"", &Author{FullName: long(255), Bio: new(long(1000))}},
		{"bio must not contain a null character", &Author{FullName: "Ann", Bio: new("a\x00b")}},
		{"name is required", &Category{Name: " "}},
		{"name must be at most 255 characters long", &Category{Name: long(256)}},
		{"inventory number is required", &Copy{InventoryNo: " "}},
		{"", &Copy{InventoryNo: long(100)}},
		{"inventory number must be at most 100 characters long", &Copy{InventoryNo: long(101)}},
	}
	for i, tt := range tests {
		got := ""
		if err := tt.record.Normalize(); err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("case %d, %T: got %q, want %q", i+1, tt.record, got, tt.want)
		}
	}
}
