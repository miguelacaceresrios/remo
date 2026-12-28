// Package store abre la base SQLite de Remo, aplica las migraciones y hace las copias.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite" // SQLite en Go puro: compila para Windows sin CGO
)

// TimeLayout es como se guardan los instantes, siempre en UTC.
const TimeLayout = "2006-01-02 15:04:05"

func Stamp(t time.Time) string { return t.UTC().Format(TimeLayout) }

// Open abre (o crea) la base y la deja en la última versión del esquema.
func Open(path string) (*sql.DB, error) {
	params := url.Values{"_pragma": {"foreign_keys(1)", "journal_mode(WAL)", "synchronous(FULL)", "busy_timeout(5000)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+params.Encode())
	if err != nil {
		return nil, err
	}
	// Un gimnasio no necesita más de una conexión, y así no hay choques de escritura.
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("actualizar el esquema: %w", err)
	}
	return db, nil
}

// Tx ejecuta fn en una transacción: todo o nada.
func Tx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Audit deja constancia de quién hizo qué. Va en la misma transacción que la acción.
func Audit(ctx context.Context, tx *sql.Tx, now time.Time, userID int64, action, detail string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_log (at, user_id, action, detail) VALUES (?, ?, ?, ?)`, Stamp(now), userID, action, detail)
	return err
}

func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("la base es de una versión más nueva de Remo (%d); actualiza el programa", version)
	}
	for ; version < len(migrations); version++ {
		err := Tx(context.Background(), db, func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[version]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migración %d: %w", version+1, err)
		}
	}
	return nil
}

// Backup deja una copia consistente del día en dir, aunque Remo esté en uso, y
// conserva las keep más recientes. Si la de hoy ya existe, no hace nada.
func Backup(ctx context.Context, db *sql.DB, dir string, now time.Time, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "remo-"+now.Format("2006-01-02")+".db")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	// Se escribe aparte y se renombra: si se va la luz a mitad, no queda una copia dañada con buen nombre.
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}

	copies, err := filepath.Glob(filepath.Join(dir, "remo-????-??-??.db"))
	if err != nil {
		return "", err
	}
	sort.Strings(copies)
	for len(copies) > keep {
		if err := os.Remove(copies[0]); err != nil {
			return "", err
		}
		copies = copies[1:]
	}
	return path, nil
}
