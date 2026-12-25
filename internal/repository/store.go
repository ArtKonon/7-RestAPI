package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store reads and changes the library. PostgreSQL checks the rules that need more than one
// record, such as one active loan for a copy, and rules has the answer for each of them.
// Only the rule about the last admin is Go code, in UpdateRole.
type Store struct {
	db *gorm.DB
}

// NewStore returns the store on db.
func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// one returns the row that query finds, or the error missing when there is none.
func one[T any](query *gorm.DB, missing error) (T, error) {
	var row T
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, missing
	}
	return row, translate(err)
}

// all returns the rows that query finds. Without rows the slice is empty, not nil: JSON
// shows [] and not null.
func all[T any](query *gorm.DB) ([]T, error) {
	rows := make([]T, 0)
	err := query.Find(&rows).Error
	return rows, translate(err)
}

// forUpdate locks the rows of a query until the transaction ends. Another transaction
// that wants the same rows waits, and then it reads their new values.
var forUpdate = clause.Locking{Strength: clause.LockingStrengthUpdate}

// likePattern finds search anywhere in a lowercase text. The wildcards in it match
// literally.
func likePattern(search string) string {
	return "%" + likeEscaper.Replace(strings.ToLower(search)) + "%"
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
