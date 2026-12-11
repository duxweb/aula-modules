package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/duxweb/oro"
)

// LongColumns widens narrow MySQL BLOB/TEXT (64 KiB) columns on existing
// databases to LONGBLOB/LONGTEXT so large Eino checkpoints, chat messages,
// instructions, skills, and tool payloads are never silently truncated.
func LongColumns(ctx context.Context, db *oro.DB) error {
	dialect, err := db.Dialect()
	if err != nil {
		return err
	}
	if !oro.IsMySQL(dialect.Name()) {
		return nil
	}
	sqlDB, err := db.SQLDB()
	if err != nil {
		return err
	}
	targets := []struct {
		table  string
		column string
		target string
	}{
		{"runa_ai_checkpoints", "data", "LONGBLOB"},
		{"runa_ai_session_messages", "message", "LONGTEXT"},
		{"ai_assistants", "instruction", "LONGTEXT"},
		{"ai_skills", "content", "LONGTEXT"},
		{"ai_approvals", "arguments", "LONGTEXT"},
		{"ai_tool_audits", "arguments", "LONGTEXT"},
		{"ai_pending_tools", "arguments", "LONGTEXT"},
		{"ai_mcp_tools", "input_schema", "LONGTEXT"},
	}
	const query = "SELECT data_type, is_nullable FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?"
	for _, item := range targets {
		table := db.TableName(item.table)
		var dataType, isNullable string
		if err := sqlDB.QueryRowContext(ctx, query, table, item.column).Scan(&dataType, &isNullable); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		lower := strings.ToLower(strings.TrimSpace(dataType))
		needsAlter := false
		if item.target == "LONGBLOB" {
			needsAlter = lower == "blob" || lower == "tinyblob" || lower == "mediumblob"
		} else {
			needsAlter = lower == "text" || lower == "tinytext" || lower == "mediumtext"
		}
		if !needsAlter {
			continue
		}
		nullable := "NOT NULL"
		if strings.EqualFold(strings.TrimSpace(isNullable), "YES") {
			nullable = "NULL"
		}
		stmt := fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s %s %s", dialect.QuoteIdent(table), dialect.QuoteIdent(item.column), item.target, nullable)
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
