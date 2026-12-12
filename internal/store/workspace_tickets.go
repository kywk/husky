package store

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"husky/internal/domain"
)

const ticketKeyPlaceholder = "{ticketKey}"

func ValidTicketURLTemplate(template string) bool {
	if template == "" {
		return true
	}
	if utf8.RuneCountInString(template) > 512 || !strings.Contains(template, ticketKeyPlaceholder) ||
		!(strings.HasPrefix(template, "https://") || strings.HasPrefix(template, "http://")) {
		return false
	}
	u, err := url.Parse(template)
	return err == nil && u.Hostname() != "" && u.User == nil
}

func TicketURL(template, key string) string {
	if key == "" || template == "" {
		return ""
	}
	encoded := strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
	return strings.ReplaceAll(template, ticketKeyPlaceholder, encoded)
}

type TicketMetadata struct {
	WorkspaceID string `json:"workspaceId"`
	TicketKey   string `json:"ticketKey"`
	domain.TicketFields
	UpdatedBy string     `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

type ticketQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// ReadTicketMetadata also expands links for tickets without a saved title.
func ReadTicketMetadata(ctx context.Context, db ticketQueryer, workspace string, keys []string) (map[string]TicketMetadata, error) {
	rows, err := db.Query(ctx, `
		SELECT k.ticket_key, w.ticket_url_template, COALESCE(m.title, ''), COALESCE(m.notes, ''),
		       COALESCE(m.updated_by, ''), m.updated_at
		FROM workspaces w CROSS JOIN unnest($2::text[]) k(ticket_key)
		LEFT JOIN workspace_ticket_metadata m ON m.workspace_id=w.id AND m.ticket_key=k.ticket_key
		WHERE w.id=$1`, workspace, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]TicketMetadata, len(keys))
	for rows.Next() {
		var template string
		item := TicketMetadata{WorkspaceID: workspace}
		if err := rows.Scan(&item.TicketKey, &template, &item.Title, &item.Notes, &item.UpdatedBy, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.ExternalURL = TicketURL(template, item.TicketKey)
		if item.UpdatedAt != nil {
			utc := item.UpdatedAt.UTC()
			item.UpdatedAt = &utc
		}
		result[item.TicketKey] = item
	}
	return result, rows.Err()
}
