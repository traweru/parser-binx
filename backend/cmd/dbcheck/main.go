package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	candidates := []string{
		"postgres://postgres:221387@127.0.0.1:5432/parser_binx?sslmode=disable",
		"postgres://postgres:221387@127.0.0.1:5432/parser%20binx?sslmode=disable",
		"postgres://postgres:221387@127.0.0.1:5432/postgres?sslmode=disable",
	}
	for _, dsn := range candidates {
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			fmt.Printf("OPEN FAIL: %s -> %v\n", dsn, err)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		err = db.PingContext(ctx)
		cancel()
		_ = db.Close()
		if err != nil {
			fmt.Printf("PING FAIL: %s -> %v\n", dsn, err)
			continue
		}
		fmt.Printf("OK: %s\n", dsn)
	}
}
