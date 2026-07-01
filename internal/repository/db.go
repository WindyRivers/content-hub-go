package repository

import (
	"time"

	"github.com/WindyRivers/content-hub-go/internal/config"
	"github.com/WindyRivers/content-hub-go/internal/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// NewDB opens the MySQL connection pool used by every repository. Connection
// pool limits are set explicitly: an unbounded pool can exhaust MySQL's
// max_connections under load, while too small a pool serialises requests.
func NewDB(cfg *config.Config) (*gorm.DB, error) {
	logLevel := gormlogger.Warn
	if !cfg.IsProduction() {
		logLevel = gormlogger.Info
	}

	db, err := gorm.Open(mysql.Open(cfg.MySQL.DSN()), &gorm.Config{
		Logger:                                   gormlogger.Default.LogMode(logLevel),
		PrepareStmt:                              true, // cache prepared statements
		DisableForeignKeyConstraintWhenMigrating: true,
	})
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
