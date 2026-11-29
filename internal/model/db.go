package model

import (
	"fmt"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// OpenDB initializes the GORM database connection (SQLite WAL or PostgreSQL) and runs schema migrations.
func OpenDB(driver, dsn string) (*gorm.DB, error) {
	var dialector gorm.Dialector

	switch strings.ToLower(driver) {
	case "sqlite", "":
		sqliteDSN := dsn
		if !strings.Contains(sqliteDSN, "?") {
			sqliteDSN += "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
		}
		dialector = sqlite.Open(sqliteDSN)
	case "postgres", "postgresql":
		dialector = postgres.Open(dsn)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", driver)
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("open db failed: %w", err)
	}

	if err := db.AutoMigrate(
		&User{},
		&WAChannel{},
		&Contact{},
		&ContactIdentity{},
		&ContactFollowUp{},
		&ContactCollaborator{},
		&Conversation{},
		&Message{},
		&PaymentWhitelist{},
		&RiskAlert{},
		&AlertNotifier{},
		&RoutingRule{},
		&SystemSetting{},
		&AIRunLog{},
		&AIPendingDraft{},
		&AICopilotMessage{},
		&KnowledgeCategory{},
		&KnowledgeItem{},
		&KnowledgeChunk{},
	); err != nil {
		return nil, fmt.Errorf("auto migrate failed: %w", err)
	}

	return db, nil
}

// CloseDB cleanly closes the underlying sql.DB connection pool (essential for SQLite WAL on Windows).
func CloseDB(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

