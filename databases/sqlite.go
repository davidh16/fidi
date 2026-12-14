package databases

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/migrations"

	"github.com/golang-migrate/migrate/v4"
	migrateSqlite "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

// SqliteDatabasePath returns DATABASE_PATH, or bridge.db in the data folder of the bridge when it is empty.
func SqliteDatabasePath() (string, error) {
	return bridge_data.PathSetting("DATABASE_PATH", "bridge.db")
}

// NewSqliteDatabase opens the database file at SqliteDatabasePath and applies all migrations.
func NewSqliteDatabase() (*gorm.DB, error) {
	databasePath, err := SqliteDatabasePath()
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(databasePath), 0o700); err != nil {
		return nil, fmt.Errorf("create the database folder: %w", err)
	}

	databaseDsn := databasePath + "?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000"

	database, err := gorm.Open(sqlite.Open(databaseDsn), &gorm.Config{
		TranslateError: true,
		Logger:         gormLogger.Discard,
	})
	if err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}

	sqlDatabase, err := database.DB()
	if err != nil {
		return nil, fmt.Errorf("get the database connection pool: %w", err)
	}

	sqlDatabase.SetMaxOpenConns(1)

	migrationSource, err := iofs.New(migrations.MigrationFiles, ".")
	if err != nil {
		return nil, fmt.Errorf("read the migration files: %w", err)
	}

	migrationDatabase, err := migrateSqlite.WithInstance(sqlDatabase, &migrateSqlite.Config{})
	if err != nil {
		return nil, fmt.Errorf("prepare the migrations: %w", err)
	}

	migrator, err := migrate.NewWithInstance("iofs", migrationSource, "sqlite3", migrationDatabase)
	if err != nil {
		return nil, fmt.Errorf("prepare the migrations: %w", err)
	}

	if err := migrator.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return nil, fmt.Errorf("apply the migrations: %w", err)
	}

	return database, nil
}
