package service

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestUniqueConstraintMapping(t *testing.T) {
	for _, err := range []error{gorm.ErrDuplicatedKey, &pgconn.PgError{Code: "23505"}, errors.New("UNIQUE constraint failed: mcp_virtual_mcps.slug")} {
		wrapped := fmt.Errorf("create: %w", err)
		var conflict ConflictError
		if !isUniqueConstraintErr(wrapped) || !errors.As(uniqueConflict(wrapped), &conflict) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{nil, &pgconn.PgError{Code: "23503"}, errors.New("incomplete 23505 text")} {
		if isUniqueConstraintErr(err) || uniqueConflict(err) != err {
			t.Fatal(err)
		}
	}
}
