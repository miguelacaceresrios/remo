// Package member maneja a los socios. La cédula es su identificador de ingreso (R2).
package member

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/miguelacaceresrios/remo/internal/store"
)

var (
	ErrNotFound      = errors.New("ese socio no existe")
	ErrDocument      = errors.New("la cédula debe tener entre 4 y 12 números")
	ErrDocumentTaken = errors.New("ya hay un socio con esa cédula")
	ErrName          = errors.New("falta el nombre")
)

type Member struct {
	ID         int64  `json:"id"`
	DocumentID string `json:"document_id"`
	FullName   string `json:"full_name"`
	Phone      string `json:"phone"`
	Notes      string `json:"notes"`
	Photo      string `json:"photo,omitempty"` // nombre del archivo
}

// Document deja solo los dígitos: "1.098.765-4" y "10987654" son la misma cédula.
func Document(s string) (string, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == '.' || r == ',' || r == '-':
		default:
			return "", ErrDocument
		}
	}
	if b.Len() < 4 || b.Len() > 12 {
		return "", ErrDocument
	}
	return b.String(), nil
}

func (m *Member) normalize() error {
	doc, err := Document(m.DocumentID)
	if err != nil {
		return err
	}
	m.DocumentID = doc
	m.FullName = strings.Join(strings.Fields(m.FullName), " ")
	m.Phone = strings.TrimSpace(m.Phone)
	m.Notes = strings.TrimSpace(m.Notes)
	if m.FullName == "" {
		return ErrName
	}
	return nil
}

// Querier es *sql.DB o *sql.Tx.
type Querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const columns = `id, document_id, full_name, phone, notes, COALESCE(photo_path, '')`

func scan(row interface{ Scan(...any) error }) (Member, error) {
	var m Member
	err := row.Scan(&m.ID, &m.DocumentID, &m.FullName, &m.Phone, &m.Notes, &m.Photo)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return m, err
}

func Get(ctx context.Context, q Querier, id int64) (Member, error) {
	return scan(q.QueryRowContext(ctx, `SELECT `+columns+` FROM members WHERE id = ?`, id))
}

func ByDocument(ctx context.Context, q Querier, doc string) (Member, error) {
	return scan(q.QueryRowContext(ctx, `SELECT `+columns+` FROM members WHERE document_id = ?`, doc))
}

// Save crea el socio si no tiene ID, o lo actualiza.
func Save(ctx context.Context, tx *sql.Tx, now time.Time, m Member) (Member, error) {
	if err := m.normalize(); err != nil {
		return m, err
	}
	other, err := ByDocument(ctx, tx, m.DocumentID)
	switch {
	case err == nil && other.ID != m.ID:
		return m, ErrDocumentTaken
	case err != nil && !errors.Is(err, ErrNotFound):
		return m, err
	}

	if m.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO members (document_id, full_name, phone, notes, created_at) VALUES (?, ?, ?, ?, ?)`,
			m.DocumentID, m.FullName, m.Phone, m.Notes, store.Stamp(now))
		if err != nil {
			return m, err
		}
		m.ID, err = res.LastInsertId()
		return m, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE members SET document_id = ?, full_name = ?, phone = ?, notes = ? WHERE id = ?`,
		m.DocumentID, m.FullName, m.Phone, m.Notes, m.ID)
	if err != nil {
		return m, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return m, errors.Join(err, ErrNotFound)
	}
	return Get(ctx, tx, m.ID)
}

func SetPhoto(ctx context.Context, tx *sql.Tx, id int64, file string) error {
	res, err := tx.ExecContext(ctx, `UPDATE members SET photo_path = ? WHERE id = ?`, file, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

// Search busca por cédula o por palabras del nombre, sin importar tildes ni orden.
// Recorre todos los socios: con unos miles tarda milisegundos, y SQLite no sabe comparar sin tildes.
func Search(ctx context.Context, q Querier, text string, limit int) ([]Member, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+columns+` FROM members ORDER BY full_name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	words := strings.Fields(fold(text))
	found := []Member{}
	for rows.Next() && len(found) < limit {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		if matches(m, words) {
			found = append(found, m)
		}
	}
	return found, rows.Err()
}

func matches(m Member, words []string) bool {
	name := fold(m.FullName)
	for _, w := range words {
		digits := strings.NewReplacer(".", "", "-", "").Replace(w)
		if !strings.Contains(name, w) && !strings.HasPrefix(m.DocumentID, digits) {
			return false
		}
	}
	return true
}
