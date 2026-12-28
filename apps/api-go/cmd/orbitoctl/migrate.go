package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/orbito/api-go/db/migrations"
	"github.com/orbito/api-go/internal/config"
	"github.com/pressly/goose/v3"
)

const (
	gooseTableName   = "goose_db_version"
	migrationsFSDir  = "."
	migrateOpTimeout = 60 * time.Second
)

// knownPrismaMigrations maps historical Prisma migration directory names to goose version IDs.
var knownPrismaMigrations = map[string]int64{
	"20261106114254_init_the_orbit":          20261106114254,
	"20261210120000_user_sessions":           20261210120000,
	"20261210130000_task_optimistic_version": 20261210130000,
	"20261210140000_background_job_outbox":   20261210140000,
	"20261210150000_automation_controls":     20261210150000,
}

func configureGoose() error {
	goose.SetBaseFS(migrations.FS)
	goose.SetTableName(gooseTableName)
	return goose.SetDialect("postgres")
}

func resolveMigrationsDiskDir() (string, error) {
	candidates := []string{
		"db/migrations",
		"apps/api-go/db/migrations",
	}
	for _, dir := range candidates {
		info, err := os.Stat(dir)
		if err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", errors.New("could not locate apps/api-go/db/migrations directory")
}

func handleMigrateCommand(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: orbitoctl db migrate [status|version|up|up-to <ver>|down|down-to <ver>|create <name>|baseline]")
		os.Exit(1)
	}

	sub := args[0]
	if sub == "create" {
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			fmt.Fprintln(os.Stderr, "Usage: orbitoctl db migrate create <migration_name>")
			os.Exit(1)
		}
		dir, err := resolveMigrationsDiskDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Migration create failed: %v\n", err)
			os.Exit(1)
		}
		if err := goose.Create(nil, dir, args[1], "sql"); err != nil {
			fmt.Fprintf(os.Stderr, "Migration create failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	loadDotEnv()
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load configuration: %v\n", err)
		os.Exit(1)
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is not set")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), migrateOpTimeout)
	defer cancel()

	sqlDB, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Database open error: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = sqlDB.Close() }()

	if err := sqlDB.PingContext(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Database ping failed: %v\n", err)
		os.Exit(1)
	}

	if err := runMigrateAction(ctx, sqlDB, sub, args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Migration %s failed: %v\n", sub, err)
		os.Exit(1)
	}
}

func runMigrateAction(ctx context.Context, sqlDB *sql.DB, sub string, rest []string) error {
	if err := configureGoose(); err != nil {
		return fmt.Errorf("configure goose: %w", err)
	}

	switch sub {
	case "status":
		return goose.StatusContext(ctx, sqlDB, migrationsFSDir)
	case "version":
		ver, err := goose.GetDBVersionContext(ctx, sqlDB)
		if err != nil {
			return err
		}
		fmt.Printf("Current goose DB version: %d\n", ver)
		return nil
	case "up":
		return goose.UpContext(ctx, sqlDB, migrationsFSDir)
	case "up-to":
		ver, err := parseTargetVersion(rest, "up-to")
		if err != nil {
			return err
		}
		return goose.UpToContext(ctx, sqlDB, migrationsFSDir, ver)
	case "down":
		return goose.DownContext(ctx, sqlDB, migrationsFSDir)
	case "down-to":
		ver, err := parseTargetVersion(rest, "down-to")
		if err != nil {
			return err
		}
		return goose.DownToContext(ctx, sqlDB, migrationsFSDir, ver)
	case "baseline":
		stamped, err := baselineFromPrisma(ctx, sqlDB)
		if err != nil {
			return err
		}
		fmt.Printf("Baseline complete: stamped %d migration(s) into %s\n", stamped, gooseTableName)
		return nil
	default:
		return fmt.Errorf("unknown migrate subcommand: %s", sub)
	}
}

func parseTargetVersion(args []string, cmd string) (int64, error) {
	if len(args) < 1 {
		return 0, fmt.Errorf("usage: orbitoctl db migrate %s <version>", cmd)
	}
	ver, err := strconv.ParseInt(strings.TrimSpace(args[0]), 10, 64)
	if err != nil || ver < 0 {
		return 0, fmt.Errorf("invalid migration version %q", args[0])
	}
	return ver, nil
}

// baselineFromPrisma records already-applied Prisma migrations in goose_db_version
// without re-executing SQL. It is idempotent and refuses to run on an empty database.
func baselineFromPrisma(ctx context.Context, sqlDB *sql.DB) (int, error) {
	var usersExists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&usersExists); err != nil {
		return 0, fmt.Errorf("check existing schema: %w", err)
	}
	if !usersExists {
		return 0, errors.New("refusing to baseline an empty database (table public.users does not exist); run 'db migrate up' instead")
	}

	var prismaTableExists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT to_regclass('public._prisma_migrations') IS NOT NULL`).Scan(&prismaTableExists); err != nil {
		return 0, fmt.Errorf("check _prisma_migrations: %w", err)
	}
	if !prismaTableExists {
		return 0, errors.New("table public._prisma_migrations does not exist; cannot safely infer applied migrations")
	}

	appliedNames, err := loadAppliedPrismaNames(ctx, sqlDB)
	if err != nil {
		return 0, err
	}
	if len(appliedNames) == 0 {
		return 0, errors.New("no completed rows found in _prisma_migrations")
	}

	// Ensure goose_db_version table exists via goose itself.
	if _, err := goose.EnsureDBVersionContext(ctx, sqlDB); err != nil {
		return 0, fmt.Errorf("ensure goose_db_version: %w", err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin baseline transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stamped := 0
	for _, name := range appliedNames {
		ver, ok := knownPrismaMigrations[name]
		if !ok {
			continue
		}
		inserted, err := stampGooseVersion(ctx, tx, ver)
		if err != nil {
			return 0, err
		}
		if inserted {
			stamped++
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit baseline transaction: %w", err)
	}
	return stamped, nil
}

func loadAppliedPrismaNames(ctx context.Context, sqlDB *sql.DB) ([]string, error) {
	rows, err := sqlDB.QueryContext(ctx, `
		SELECT migration_name
		FROM "_prisma_migrations"
		WHERE finished_at IS NOT NULL AND rolled_back_at IS NULL
		ORDER BY migration_name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query _prisma_migrations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan _prisma_migrations row: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate _prisma_migrations: %w", err)
	}
	return names, nil
}

func stampGooseVersion(ctx context.Context, tx *sql.Tx, version int64) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(
		ctx,
		`SELECT EXISTS(SELECT 1 FROM "goose_db_version" WHERE version_id = $1 AND is_applied = true)`,
		version,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check goose_db_version for %d: %w", version, err)
	}
	if exists {
		return false, nil
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO "goose_db_version" (version_id, is_applied) VALUES ($1, true)`,
		version,
	); err != nil {
		return false, fmt.Errorf("insert goose_db_version %d: %w", version, err)
	}
	return true, nil
}

