package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/miguelacaceresrios/remo/internal/store"
)

// Una base creada por el esqueleto (sin user_version) conserva sus datos al actualizar.
func TestUpgradeFromSkeleton(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remo.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`
		CREATE TABLE plans (id INTEGER PRIMARY KEY, name TEXT NOT NULL, price INTEGER NOT NULL, kind TEXT NOT NULL DEFAULT 'mes');
		CREATE TABLE members (id INTEGER PRIMARY KEY, document_id TEXT NOT NULL UNIQUE, full_name TEXT NOT NULL, photo_path TEXT, created_at TEXT NOT NULL DEFAULT (datetime('now')));
		CREATE TABLE memberships (id INTEGER PRIMARY KEY, member_id INTEGER NOT NULL REFERENCES members(id), plan_id INTEGER REFERENCES plans(id), starts_at TEXT NOT NULL, ends_at TEXT NOT NULL, frozen INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE payments (id INTEGER PRIMARY KEY, member_id INTEGER NOT NULL REFERENCES members(id), amount INTEGER NOT NULL, paid_at TEXT NOT NULL DEFAULT (datetime('now')), voided INTEGER NOT NULL DEFAULT 0, void_reason TEXT, user_id INTEGER REFERENCES users(id));
		INSERT INTO plans VALUES (1, 'Mensual', 80000, 'mes');
		INSERT INTO members (id, document_id, full_name) VALUES (1, '10000001', 'Ana');
		INSERT INTO memberships VALUES (1, 1, 1, '2026-01-05', '2026-02-05', 1);
		INSERT INTO payments (id, member_id, amount, voided) VALUES (1, 1, 80000, 1), (2, 1, 80000, 0);`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	for range 2 { // la segunda vez no hay nada que migrar
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var name string
		var frozen, voided int
		err = db.QueryRow(`SELECT plan_name, frozen_on IS NOT NULL, (SELECT COUNT(*) FROM payments WHERE voided_at IS NOT NULL) FROM memberships`).Scan(&name, &frozen, &voided)
		if err != nil || name != "Mensual" || frozen != 1 || voided != 1 {
			t.Fatalf("%q %d %d %v", name, frozen, voided, err)
		}
		db.Close()
	}
}

func TestBackupCanBeRestoredAndOldOnesGo(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "remo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO members (document_id, full_name) VALUES ('10000001', 'Ana')`); err != nil {
		t.Fatal(err)
	}

	copies := filepath.Join(dir, "copias")
	day := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	var last string
	for i := range 5 {
		if last, err = store.Backup(context.Background(), db, copies, day.AddDate(0, 0, i), 3); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := os.ReadDir(copies)
	if len(files) != 3 || files[2].Name() != filepath.Base(last) {
		t.Fatalf("quedaron %v", files)
	}
	restored, err := store.Open(last)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var n int
	if err := restored.QueryRow(`SELECT COUNT(*) FROM members`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("la copia tiene %d socios: %v", n, err)
	}
}
