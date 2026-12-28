// Package importer trae socios y mensualidades desde un CSV, por ejemplo el que
// se exporta de Coloso o de Excel. Se puede repetir: no duplica nada.
package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/store"
)

type Problem struct {
	Line   int
	Reason string // sin datos personales: la salida puede terminar en un chat o un correo
}

type Result struct {
	Rows, NewMembers, NewMemberships, Repeated int
	Problems                                   []Problem
}

// errDryRun deshace la transacción de un ensayo.
var errDryRun = errors.New("ensayo")

// Columnas aceptadas. Las tres primeras son obligatorias.
var aliases = map[string][]string{
	"document": {"document_id", "cedula", "cédula", "documento", "identificacion", "identificación"},
	"name":     {"full_name", "nombre", "nombres", "nombre completo", "cliente"},
	"ends":     {"ends_at", "fecha_fin", "vence", "vencimiento", "fecha vencimiento"},
	"starts":   {"starts_at", "fecha_inicio", "inicio", "fecha inicio"},
	"plan":     {"plan", "plan_name", "mensualidad", "tarifa"},
	"phone":    {"phone", "telefono", "teléfono", "celular"},
}

// Import lee el CSV completo en una transacción. Las filas malas se saltan y se
// informan; si dryRun es verdadero, no guarda nada.
func Import(ctx context.Context, db *sql.DB, now time.Time, r io.Reader, dryRun bool) (Result, error) {
	var result Result
	reader, err := newReader(r)
	if err != nil {
		return result, err
	}
	header, err := reader.Read()
	if err != nil {
		return result, errors.New("el archivo está vacío")
	}
	cols, err := columns(header)
	if err != nil {
		return result, err
	}

	err = store.Tx(ctx, db, func(tx *sql.Tx) error {
		for {
			record, err := reader.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			result.Rows++
			if err != nil {
				var parse *csv.ParseError
				if !errors.As(err, &parse) {
					return err
				}
				result.Problems = append(result.Problems, Problem{parse.Line, "la fila está mal formada"})
				continue
			}
			line, _ := reader.FieldPos(0)
			row, err := parseRow(record, cols)
			if err != nil {
				result.Problems = append(result.Problems, Problem{line, err.Error()})
				continue
			}
			if err := save(ctx, tx, now, row, &result); err != nil {
				return fmt.Errorf("línea %d: %w", line, err)
			}
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		err = nil
	}
	return result, err
}

// newReader entiende lo que suele salir de Excel en español: BOM, ANSI y punto y coma.
func newReader(r io.Reader) (*csv.Reader, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		if data, err = charmap.Windows1252.NewDecoder().Bytes(data); err != nil {
			return nil, err
		}
	}
	first, _, _ := bytes.Cut(data, []byte("\n"))
	reader := csv.NewReader(bytes.NewReader(data))
	if bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		reader.Comma = ';'
	}
	reader.TrimLeadingSpace = true
	return reader, nil
}

func columns(header []string) (map[string]int, error) {
	cols := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(h))
		for field, names := range aliases {
			for _, name := range names {
				if h == name {
					cols[field] = i
				}
			}
		}
	}
	for _, required := range []string{"document", "name", "ends"} {
		if _, ok := cols[required]; !ok {
			return nil, fmt.Errorf("falta una columna: %s", strings.Join(aliases[required], ", "))
		}
	}
	return cols, nil
}

type row struct {
	member       member.Member
	plan         string
	starts, ends date.Date
}

func parseRow(record []string, cols map[string]int) (row, error) {
	field := func(name string) string {
		if i, ok := cols[name]; ok {
			return strings.TrimSpace(record[i])
		}
		return ""
	}
	var r row
	doc, err := member.Document(field("document"))
	if err != nil {
		return r, err
	}
	r.member = member.Member{DocumentID: doc, FullName: field("name"), Phone: field("phone")}
	if r.member.FullName == "" {
		return r, member.ErrName
	}
	r.plan = field("plan")
	if r.plan == "" {
		r.plan = "Importada"
	}
	if field("ends") == "" {
		return r, nil // socio sin mensualidad: se guarda solo la persona
	}
	if r.ends, err = parseDate(field("ends")); err != nil {
		return r, err
	}
	r.starts = r.ends
	if text := field("starts"); text != "" {
		if r.starts, err = parseDate(text); err != nil {
			return r, err
		}
	}
	if r.starts > r.ends {
		return r, errors.New("la fecha de inicio es posterior a la de vencimiento")
	}
	return r, nil
}

// parseDate acepta AAAA-MM-DD y día/mes/año, que es como lo escribe un Windows en español.
func parseDate(s string) (date.Date, error) {
	s, _, _ = strings.Cut(s, " ") // Access agrega la hora
	for _, layout := range []string{"2006-01-02", "2/1/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() < 1990 || t.Year() > 2100 {
				break
			}
			return date.Of(t), nil
		}
	}
	return "", errors.New("una fecha no es válida (se espera AAAA-MM-DD o DD/MM/AAAA)")
}

func save(ctx context.Context, tx *sql.Tx, now time.Time, r row, result *Result) error {
	m, err := member.ByDocument(ctx, tx, r.member.DocumentID)
	if errors.Is(err, member.ErrNotFound) {
		// Si ya existe no se toca: puede que en Remo lo hayan corregido.
		if m, err = member.Save(ctx, tx, now, r.member); err == nil {
			result.NewMembers++
		}
	}
	if err != nil {
		return err
	}
	if r.ends == "" {
		return nil
	}

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE member_id = ? AND plan_name = ? AND imported_key = ?)`,
		m.ID, r.plan, r.key()).Scan(&exists); err != nil {
		return err
	}
	if exists {
		result.Repeated++
		return nil
	}
	// Precio cero: lo que se debía o se pagó en el sistema viejo no entra a la caja de Remo.
	if _, err := tx.ExecContext(ctx, `INSERT INTO memberships (member_id, plan_name, price, starts_at, ends_at, created_at, imported_key) VALUES (?, ?, 0, ?, ?, ?, ?)`,
		m.ID, r.plan, r.starts, r.ends, store.Stamp(now), r.key()); err != nil {
		return err
	}
	result.NewMemberships++
	return nil
}

// key identifica la mensualidad por sus fechas originales: congelarla en Remo mueve
// el vencimiento, y repetir la importación no debe crear otra.
func (r row) key() string { return string(r.starts) + "/" + string(r.ends) }
