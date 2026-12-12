package database

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var Pool *pgxpool.Pool
var WebsitePool *pgxpool.Pool

func createPool(ctx context.Context, envName string) (*pgxpool.Pool, error) {
	databaseURL := strings.TrimSpace(os.Getenv(envName))
	if databaseURL == "" {
		return nil, fmt.Errorf("%s is not set", envName)
	}

	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", envName, err)
	}

	config.MaxConns = 5
	config.MinConns = 0

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("failed to create %s pool: %w", envName, err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to connect using %s: %w", envName, err)
	}

	return pool, nil
}

// InitDB initializes the Discord database connection.
func InitDB(ctx context.Context) error {
	pool, err := createPool(ctx, "DATABASE_URL")
	if err != nil {
		return err
	}

	Pool = pool
	return nil
}

// InitWebsiteDB initializes the CSMetrics website database connection.
func InitWebsiteDB(ctx context.Context) error {
	pool, err := createPool(ctx, "WEBSITE_DATABASE_URL")
	if err != nil {
		return err
	}

	WebsitePool = pool
	return nil
}

func CloseDB() {
	if Pool != nil {
		Pool.Close()
		Pool = nil
	}

	if WebsitePool != nil {
		WebsitePool.Close()
		WebsitePool = nil
	}
}
