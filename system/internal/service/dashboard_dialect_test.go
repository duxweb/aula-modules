package service

import (
	"strings"
	"testing"
)

func TestSQLLocalDayExprPostgresDialects(t *testing.T) {
	for _, dialect := range []string{"pgsql", "postgres", "postgresql"} {
		exprUTC := sqlLocalDayExpr(dialect, "created_at", 0)
		wantUTC := "TO_CHAR(created_at, 'YYYY-MM-DD')"
		if exprUTC != wantUTC {
			t.Fatalf("dialect %q (offset=0) emitted %q, want %q", dialect, exprUTC, wantUTC)
		}
		exprLocal := sqlLocalDayExpr(dialect, "created_at", 28800)
		wantLocal := "TO_CHAR(created_at + INTERVAL '28800 seconds', 'YYYY-MM-DD')"
		if exprLocal != wantLocal {
			t.Fatalf("dialect %q (offset=28800) emitted %q, want %q", dialect, exprLocal, wantLocal)
		}
		if strings.Contains(exprUTC, "AT TIME ZONE") || strings.Contains(exprLocal, "AT TIME ZONE") {
			t.Fatalf("dialect %q unexpectedly used AT TIME ZONE: utc=%q local=%q", dialect, exprUTC, exprLocal)
		}
	}
}
