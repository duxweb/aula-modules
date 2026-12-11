package service

import (
	"strings"
	"testing"
)

func TestSQLLocalDayExprPostgresDialects(t *testing.T) {
	for _, dialect := range []string{"pgsql", "postgres", "postgresql"} {
		exprUTC := sqlLocalDayExpr(dialect, "created_at", 0)
		if !strings.Contains(exprUTC, "TO_CHAR") || strings.Contains(exprUTC, "strftime") {
			t.Fatalf("dialect %q (offset=0) emitted unexpected SQL: %s", dialect, exprUTC)
		}
		exprLocal := sqlLocalDayExpr(dialect, "created_at", 28800)
		if !strings.Contains(exprLocal, "TO_CHAR") || !strings.Contains(exprLocal, "INTERVAL '28800 seconds'") || strings.Contains(exprLocal, "strftime") {
			t.Fatalf("dialect %q (offset=28800) emitted unexpected SQL: %s", dialect, exprLocal)
		}
	}
}
