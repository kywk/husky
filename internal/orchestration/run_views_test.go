package orchestration

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestRunHistoryRejectsInvalidCursor(t *testing.T) {
	const board = "00000000-0000-0000-0000-000000000001"
	const other = "00000000-0000-0000-0000-000000000002"
	const run = "00000000-0000-0000-0000-000000000003"
	const at = "2026-11-29T11:22:33.987654Z"
	encode := base64.RawURLEncoding.EncodeToString
	for _, cursor := range []string{
		"!",
		strings.Repeat("x", 161),
		encode([]byte(board + "|" + at)),
		encode([]byte(other + "|" + at + "|" + run)),
		encode([]byte(board + "|not-a-time|" + run)),
		encode([]byte(board + "|" + at + "|not-a-run")),
	} {
		_, err := NewQueries(nil).RunHistory(t.Context(), board, cursor, RunHistoryPageSize)
		if !errors.Is(err, ErrInvalidHistoryCursor) {
			t.Errorf("RunHistory(cursor=%q) = %v, want invalid cursor", cursor, err)
		}
	}

	unfiltered := encode([]byte(board + "|" + at + "|" + run))
	filtered := encode([]byte(board + "|" + at + "|" + run + "|dev"))
	for _, check := range []struct{ target, cursor string }{
		{"", filtered}, {"sit", filtered}, {"dev", unfiltered},
	} {
		_, err := NewQueries(nil).RunHistoryForTarget(t.Context(), board, check.target, check.cursor, RunHistoryPageSize)
		if !errors.Is(err, ErrInvalidHistoryCursor) {
			t.Errorf("RunHistoryForTarget(target=%q, cursor=%q) = %v, want invalid cursor", check.target, check.cursor, err)
		}
	}
}
