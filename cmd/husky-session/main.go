package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"husky/internal/store"
)

var errUsage = errors.New("usage: husky-session (revoke|disable) <user-uuid>")

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Getenv("HUSKY_DATABASE_URL"), os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, databaseURL string, output io.Writer) error {
	if len(args) != 2 {
		return errUsage
	}
	var apply func(*store.Store, context.Context, string) error
	switch args[0] {
	case "revoke":
		apply = (*store.Store).RevokeUserSessions
	case "disable":
		apply = (*store.Store).DisableUser
	default:
		return errUsage
	}
	var id pgtype.UUID
	if err := id.Scan(args[1]); err != nil || !strings.EqualFold(id.String(), args[1]) {
		return errors.New("user UUID must use the hyphenated UUID format")
	}
	userID := id.String()
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := apply(db, ctx, userID); err != nil {
		return fmt.Errorf("%s %s: %w", args[0], userID, err)
	}
	fmt.Fprintf(output, "%s %s: ok\n", args[0], userID)
	return nil
}
