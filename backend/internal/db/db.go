package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"nocturne/internal/auth"
	"nocturne/internal/config"
	"nocturne/migrations"
	"strings"
	"time"
)

func Open(c config.Config) (*sql.DB, error) {
	orm, err := gorm.Open(postgres.New(postgres.Config{DSN: c.DSN, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	pool, err := orm.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(20)
	pool.SetMaxIdleConns(5)
	pool.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err = orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(4684262)").Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS schema_migrations(name text PRIMARY KEY, checksum bytea NOT NULL)").Error; err != nil {
			return err
		}
		files, err := migrations.Files.ReadDir(".")
		if err != nil {
			return err
		}
		for _, f := range files {
			data, err := migrations.Files.ReadFile(f.Name())
			if err != nil {
				return err
			}
			digest := sha256.Sum256(data)
			var old []byte
			err = tx.Raw("SELECT checksum FROM schema_migrations WHERE name=?", f.Name()).Row().Scan(&old)
			if err == nil {
				if !bytes.Equal(old, digest[:]) {
					return fmt.Errorf("migration modified: %s", f.Name())
				}
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err = tx.Exec(string(data)).Error; err != nil {
				return err
			}
			if err = tx.Exec("INSERT INTO schema_migrations VALUES (?,?)", f.Name(), digest[:]).Error; err != nil {
				return err
			}
		}
		var exists bool
		if err := tx.Raw("SELECT EXISTS(SELECT FROM users)").Row().Scan(&exists); err != nil || exists {
			return err
		}
		if len(c.Password) < 16 || len(c.Password) > 256 || strings.TrimSpace(c.Admin) != c.Admin || len(c.Admin) > 64 {
			return errors.New("first start requires ADMIN_PASSWORD (16–256 bytes) and valid ADMIN_USER")
		}
		return tx.Exec("INSERT INTO users(username,password_hash,role) VALUES (?,?,'admin')", c.Admin, auth.Hash(c.Password)).Error
	}); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}
