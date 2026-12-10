// Package store abre SQLite y crea el esquema de Remo.
package store

import (
	"database/sql"

	_ "modernc.org/sqlite" // driver SQLite puro Go (sin CGO, ideal para Windows)
)

type Store struct {
	DB *sql.DB
}

// Open abre (o crea) la base de datos en path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return &Store{DB: db}, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Migrate crea las tablas si no existen. Idempotente.
func (s *Store) Migrate() error {
	_, err := s.DB.Exec(schema)
	return err
}

const schema = `
CREATE TABLE IF NOT EXISTS plans (
	id    INTEGER PRIMARY KEY,
	name  TEXT    NOT NULL,
	price INTEGER NOT NULL,          -- COP, entero
	kind  TEXT    NOT NULL DEFAULT 'mes' -- mes | dias | sesiones
);

CREATE TABLE IF NOT EXISTS members (
	id          INTEGER PRIMARY KEY,
	document_id TEXT NOT NULL UNIQUE, -- cedula
	full_name   TEXT NOT NULL,
	photo_path  TEXT,
	created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS memberships (
	id        INTEGER PRIMARY KEY,
	member_id INTEGER NOT NULL REFERENCES members(id),
	plan_id   INTEGER REFERENCES plans(id),
	starts_at TEXT NOT NULL,          -- YYYY-MM-DD
	ends_at   TEXT NOT NULL,          -- YYYY-MM-DD
	frozen    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_memberships_member ON memberships(member_id);

CREATE TABLE IF NOT EXISTS payments (
	id          INTEGER PRIMARY KEY,
	member_id   INTEGER NOT NULL REFERENCES members(id),
	amount      INTEGER NOT NULL,     -- COP
	paid_at     TEXT NOT NULL DEFAULT (datetime('now')),
	voided      INTEGER NOT NULL DEFAULT 0, -- los pagos no se borran, se anulan
	void_reason TEXT,
	user_id     INTEGER REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS access_logs (
	id          INTEGER PRIMARY KEY,
	document_id TEXT NOT NULL,
	member_id   INTEGER,
	at          TEXT NOT NULL DEFAULT (datetime('now')),
	allowed     INTEGER NOT NULL,
	reason      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_access_logs_at ON access_logs(at);

CREATE TABLE IF NOT EXISTS users (
	id       INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	role     TEXT NOT NULL DEFAULT 'recepcion'
);
`
