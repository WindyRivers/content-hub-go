package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/WindyRivers/content-hub-go/internal/config"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/pkg/logger"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Startup connection retry bounds. On a fresh `docker compose up`, MySQL's
// healthcheck can report ready (it answers on its local socket) a moment before
// it accepts TCP connections, so the app's very first dial is often refused.
// Retrying for a short window turns that boot race into a non-event instead of
// crashing the process.
const (
	dbConnectTimeout = 30 * time.Second
	dbConnectBackoff = 2 * time.Second
	dbPingTimeout    = 3 * time.Second
)

// NewDB opens the MySQL connection pool used by every repository, retrying until
// the server accepts connections or dbConnectTimeout elapses. Connection pool
// limits are set explicitly: an unbounded pool can exhaust MySQL's
// max_connections under load, while too small a pool serialises requests.
func NewDB(cfg *config.Config) (*gorm.DB, error) {
	logLevel := gormlogger.Warn
	if !cfg.IsProduction() {
		logLevel = gormlogger.Info
	}

	gormCfg := &gorm.Config{
		Logger:                                   gormlogger.Default.LogMode(logLevel),
		PrepareStmt:                              true, // cache prepared statements
		DisableForeignKeyConstraintWhenMigrating: true,
	}

	db, err := openWithRetry(cfg, gormCfg)
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.MySQL.ConnMaxLifetime)
	if cfg.MySQL.ConnMaxLifetime == 0 {
		sqlDB.SetConnMaxLifetime(time.Hour)
	}
	return db, nil
}

// openWithRetry dials MySQL until a real connection succeeds (verified with a
// Ping) or dbConnectTimeout is reached, so a database that is still starting up
// does not crash the process on boot.
func openWithRetry(cfg *config.Config, gormCfg *gorm.Config) (*gorm.DB, error) {
	deadline := time.Now().Add(dbConnectTimeout)
	for attempt := 1; ; attempt++ {
		db, err := gorm.Open(mysql.Open(cfg.MySQL.DSN()), gormCfg)
		if err == nil {
			var sqlDB *sql.DB
			if sqlDB, err = db.DB(); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), dbPingTimeout)
				err = sqlDB.PingContext(ctx)
				cancel()
				if err == nil {
					return db, nil
				}
				sqlDB.Close() // ping failed: discard this pool before retrying
			}
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("mysql unreachable after %s: %w", dbConnectTimeout, err)
		}
		logger.L().Warn("mysql not ready, retrying",
			zap.Int("attempt", attempt), zap.Error(err))
		time.Sleep(dbConnectBackoff)
	}
}

// AutoMigrate creates or updates the schema for all models.
//
// We deliberately use GORM's AutoMigrate rather than golang-migrate for this
// project. Rationale: the schema is owned entirely by this service, there are
// no destructive migrations (AutoMigrate only adds columns/indexes, never drops
// them), and it keeps the model definitions the single source of truth so there
// is no risk of the Go structs and hand-written SQL drifting apart. For a
// production system with multiple writers or the need for reversible, audited
// migrations, golang-migrate with versioned .sql files would be the right call.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(model.AllModels()...)
}
