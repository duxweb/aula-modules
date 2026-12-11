// Package upgrade contains versioned corrections for existing module data.
package upgrade

import (
	"context"
	"fmt"
	"strings"

	"github.com/duxweb/oro"
)

// Timestamps repairs columns previously declared as time-of-day rather than
// timestamps. SQLite already stores the full timestamp and needs no rewrite.
func Timestamps(ctx context.Context, db *oro.DB) error {
	dialect, err := db.Dialect()
	if err != nil {
		return err
	}
	name := dialect.Name()
	isPostgres := oro.IsPostgres(name)
	if !oro.IsMySQL(name) && !isPostgres {
		return nil
	}
	sqlDB, err := db.SQLDB()
	if err != nil {
		return err
	}
	for _, column := range []struct {
		table, field string
		nullable     bool
	}{
		{"ai_mcp_tokens", "expires_at", true}, {"ai_mcp_tokens", "revoked_at", true}, {"ai_tool_audits", "started_at", false},
	} {
		table := db.TableName(column.table)
		query := "SELECT data_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?"
		if isPostgres {
			query = "SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2"
		}
		var kind string
		if err := sqlDB.QueryRowContext(ctx, query, table, column.field).Scan(&kind); err != nil {
			return err
		}
		if !strings.HasPrefix(strings.ToLower(kind), "time") || strings.HasPrefix(strings.ToLower(kind), "timestamp") {
			continue
		}
		quotedTable, quotedField := dialect.QuoteIdent(table), dialect.QuoteIdent(column.field)
		created := dialect.QuoteIdent("created_at")
		// A time-only expiry has lost its date. Keep it expired; a revocation
		// remains revoked. Creation time also gives old audits a stable date.
		if isPostgres {
			statement := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE TIMESTAMP USING (CASE WHEN %s IS NULL THEN NULL ELSE %s END)", quotedTable, quotedField, quotedField, created)
			if _, err := sqlDB.ExecContext(ctx, statement); err != nil {
				return err
			}
		} else {
			nullable := "NOT NULL"
			if column.nullable {
				nullable = "NULL"
			}
			statement := fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s DATETIME %s", quotedTable, quotedField, nullable)
			if _, err := sqlDB.ExecContext(ctx, statement); err != nil {
				return err
			}
			if _, err := sqlDB.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s IS NOT NULL", quotedTable, quotedField, created, quotedField)); err != nil {
				return err
			}
		}
	}
	return nil
}
