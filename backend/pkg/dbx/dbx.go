// Package dbx, pgx havuzu, transaction yardımcıları ve modül bazlı SQL migrasyon çalıştırıcısını içerir.
package dbx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier hem havuz hem transaction tarafından sağlanan ortak arayüzdür; repository'ler bunu alır,
// böylece aynı kod hem tek başına hem bir transaction içinde çalışır.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB pgx havuzunu sarar.
type DB struct{ *pgxpool.Pool }

// Open bağlantı havuzunu açar ve erişimi doğrular.
func Open(ctx context.Context, url string, maxConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("veritabanı adresi geçersiz: %w", err)
	}
	if maxConns > 0 && cfg.MaxConns == 4 { // pgx varsayılanı; URL'de belirtilmediyse
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("veritabanına bağlanılamadı: %w", err)
	}
	return &DB{pool}, nil
}

// InTx fn'yi bir transaction içinde çalıştırır; hata dönerse geri alır.
func (db *DB) InTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// IsNoRows kayıt bulunamadı hatasıdır.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// IsUniqueViolation benzersizlik ihlalidir (SQLSTATE 23505); constraint adı ikinci değerdir.
func IsUniqueViolation(err error) (string, bool) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return pe.ConstraintName, true
	}
	return "", false
}

// Migrate bir modülün SQL migrasyonlarını (kök dizindeki NNNN_ad.sql dosyaları) sırayla uygular.
// Uygulananlar schema_migrations(module, version) tablosunda izlenir; her dosya kendi transaction'ında çalışır.
func Migrate(ctx context.Context, db *DB, log *slog.Logger, module string, fsys fs.FS) error {
	files, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	sort.Strings(files)

	conn, err := db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `create table if not exists schema_migrations (
		module text not null, version text not null, applied_at timestamptz not null default now(), primary key (module, version))`); err != nil {
		return err
	}
	// Aynı anda birden çok kopya başlarsa migrasyonlar sırayla uygulansın.
	if _, err := conn.Exec(ctx, `select pg_advisory_lock(727463)`); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `select pg_advisory_unlock(727463)`) }()

	applied := map[string]bool{}
	rows, err := conn.Query(ctx, `select version from schema_migrations where module = $1`, module)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()

	for _, f := range files {
		version := strings.TrimSuffix(f, ".sql")
		if applied[version] {
			continue
		}
		body, err := fs.ReadFile(fsys, f)
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migrasyon %s/%s: %w", module, version, err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations(module, version) values ($1, $2)`, module, version); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		log.Info("migrasyon uygulandı", "module", module, "version", version)
	}
	return nil
}
