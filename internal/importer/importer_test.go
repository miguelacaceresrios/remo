package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/miguelacaceresrios/remo/internal/store"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "remo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func load(t *testing.T, db *sql.DB, csv string, dryRun bool) Result {
	t.Helper()
	r, err := Import(context.Background(), db, time.Now(), strings.NewReader(csv), dryRun)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func count(t *testing.T, db *sql.DB, table string) (n int) {
	t.Helper()
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSampleFileCanBeImportedTwice(t *testing.T) {
	db := open(t)
	sample, err := os.ReadFile("../../data/sample_anon.csv")
	if err != nil {
		t.Fatal(err)
	}
	if r := load(t, db, string(sample), true); r.NewMembers != 5 || count(t, db, "members") != 0 {
		t.Fatalf("ensayo: %+v", r)
	}
	if r := load(t, db, string(sample), false); r.NewMembers != 5 || r.NewMemberships != 5 || len(r.Problems) != 0 {
		t.Fatalf("primera vez: %+v", r)
	}
	// Congelar en Remo mueve el vencimiento; repetir la importación no debe duplicarla.
	if _, err := db.Exec(`UPDATE memberships SET ends_at = '2026-12-31' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if r := load(t, db, string(sample), false); r.NewMembers != 0 || r.NewMemberships != 0 || r.Repeated != 5 {
		t.Fatalf("segunda vez: %+v", r)
	}
	if n := count(t, db, "payments"); n != 0 {
		t.Fatalf("la importación metió %d pagos a la caja", n)
	}
}

func TestSpanishExcelFile(t *testing.T) {
	db := open(t)
	text := "Cédula;Nombre;Teléfono;Plan;Vencimiento\r\n1.098.765.432;MARÍA MUÑOZ;300 123;Mensual;5/2/2026 0:00:00\r\n10000002;SIN PLAN;;;\r\n"
	ansi, err := charmap.Windows1252.NewEncoder().String(text)
	if err != nil {
		t.Fatal(err)
	}
	if r := load(t, db, ansi, false); r.NewMembers != 2 || r.NewMemberships != 1 || len(r.Problems) != 0 {
		t.Fatalf("%+v", r)
	}
	var doc, name, ends string
	if err := db.QueryRow(`SELECT document_id, full_name, ends_at FROM members JOIN memberships ON member_id = members.id`).Scan(&doc, &name, &ends); err != nil {
		t.Fatal(err)
	}
	if doc != "1098765432" || name != "MARÍA MUÑOZ" || ends != "2026-02-05" {
		t.Fatalf("%s %s %s", doc, name, ends)
	}
}

func TestBadRowsAreReportedAndSkipped(t *testing.T) {
	db := open(t)
	r := load(t, db, `cedula,nombre,inicio,vence
abc,MALA CEDULA,,2026-01-01
10000001,,,2026-01-01
10000002,MALA FECHA,,31/02/2026
10000003,AL REVES,2026-03-01,2026-01-01
10000004,COLUMNAS DE MAS,2026-01-01,2026-02-01,sobra
10000005,FECHA IMPOSIBLE,,1899-12-30
10000006,BUENA,2026-01-01,2026-02-01
`, false)
	if r.Rows != 7 || r.NewMembers != 1 || len(r.Problems) != 6 {
		t.Fatalf("%+v", r)
	}
	for i, p := range r.Problems {
		if p.Line != i+2 {
			t.Errorf("problema %d en la línea %d", i, p.Line)
		}
	}
	if _, err := Import(context.Background(), db, time.Now(), strings.NewReader("nombre,vence\nAna,2026-01-01\n"), false); err == nil {
		t.Error("sin columna de cédula debía fallar")
	}
}
