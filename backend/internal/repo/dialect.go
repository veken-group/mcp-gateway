package repo

import (
	"database/sql"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

// All fragment arguments are trusted column names or static SQL expressions.
// User-supplied values remain bound parameters.
type sqlDialect string

func dialect(db *gorm.DB) sqlDialect { return sqlDialect(db.Dialector.Name()) }

// PostgreSQL READ COMMITTED takes a new snapshot for each statement. Keep
// page counts, trends and details consistent even when new events arrive.
func readSnapshot(db *gorm.DB, read func(*gorm.DB) error) error {
	if dialect(db) == "postgres" {
		return db.Transaction(read, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	}
	return db.Transaction(read)
}

// Preserve SQLite fractional digits at bucket boundaries.
const sqliteBucketSQL = `CAST(((unixepoch(substr(started_at,1,19))-?)*1000000000 +
 CASE WHEN substr(started_at,20,1)='.' THEN CAST(substr(replace(replace(substr(started_at,21),'+00:00',''),'Z','')||'000000000',1,9) AS INTEGER) ELSE 0 END - ?) / NULLIF(?,0) AS INTEGER)`

func (d sqlDialect) bucketSQL(column string, q model.AnalysisQuery) (string, []any) {
	if d == "postgres" {
		return "CAST(FLOOR(EXTRACT(EPOCH FROM (" + column + " - CAST(? AS timestamptz))) / NULLIF(CAST(? AS bigint),0)) AS bigint)", []any{q.From.UTC(), q.BucketSeconds}
	}
	return strings.ReplaceAll(sqliteBucketSQL, "started_at", column), []any{q.From.Unix(), int64(q.From.Nanosecond()), q.BucketSeconds * 1000000000}
}

func (d sqlDialect) hourSQL() string {
	if d == "postgres" {
		return "TO_CHAR(started_at AT TIME ZONE 'Asia/Shanghai', 'HH24')"
	}
	return "strftime('%H',substr(started_at,1,19),'+8 hours')"
}

func (d sqlDialect) elapsedMS(end, start string) string {
	if d == "postgres" {
		if end == "?" {
			end = "CAST(? AS timestamptz)"
		}
		return "GREATEST(0, CAST(EXTRACT(EPOCH FROM (" + end + " - " + start + ")) * 1000 AS BIGINT))"
	}
	return "MAX(0, CAST((julianday(" + end + ") - julianday(" + start + ")) * 86400000 AS INTEGER))"
}

// Keep PG event windows and buckets in native timestamps until serialization.
// SQLite history contains several encodings and needs normalization first.
func (d sqlDialect) eventTime(expr string) string {
	if d == "postgres" {
		return expr
	}
	return "strftime('%Y-%m-%dT%H:%M:%fZ'," + expr + ")"
}

func (d sqlDialect) eventBound(t time.Time) any {
	if d == "postgres" {
		return t.UTC()
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func (d sqlDialect) eventText(column string) string {
	if d == "postgres" {
		return `TO_CHAR(` + column + ` AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')`
	}
	return column
}

func (d sqlDialect) jsonObject(fields string) string {
	if d == "postgres" {
		return "CAST(jsonb_build_object(" + fields + ") AS TEXT)"
	}
	return "json_object(" + fields + ")"
}

// Definitions are stored as text. Guard both the cast and the raw JSON field
// scanned by the catalog serializer, including legacy malformed rows.
func (d sqlDialect) validDefinition() string {
	if d == "postgres" {
		return "pg_input_is_valid(t.definition, 'jsonb')"
	}
	return "json_valid(t.definition)"
}

func (d sqlDialect) descriptionSQL() string {
	extract := "json_extract(t.definition,'$.description')"
	if d == "postgres" {
		extract = "CAST(t.definition AS jsonb) ->> 'description'"
	}
	return "CASE WHEN " + d.validDefinition() + " THEN COALESCE(" + extract + ", '') ELSE '' END"
}
