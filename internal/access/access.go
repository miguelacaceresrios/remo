// Package access decide si un socio puede entrar según su membresía.
//
// Regla principal (R1): se permite el paso si la membresía está vigente a la
// fecha. R3: se admiten N días de gracia tras el vencimiento. R4: una membresía
// congelada no permite el paso.
package access

import (
	"database/sql"
	"log"
	"time"
)

type Decision struct {
	Allowed    bool   `json:"allowed"`
	Reason     string `json:"reason"` // vigente | vencida | congelada | sin_membresia | no_registrado | fecha_invalida
	MemberName string `json:"member_name,omitempty"`
	EndsAt     string `json:"ends_at,omitempty"`
}

type Decider struct {
	db        *sql.DB
	GraceDays int
}

func NewDecider(db *sql.DB) *Decider {
	return &Decider{db: db, GraceDays: 0} // ajustar días de gracia (R3) cuando se confirme
}

const dateLayout = "2006-01-02"

// Decide evalúa la cédula y registra el intento en access_logs.
func (d *Decider) Decide(documentID string) (Decision, error) {
	var dec Decision
	var memberID sql.NullInt64

	var id int64
	var name string
	err := d.db.QueryRow(`SELECT id, full_name FROM members WHERE document_id = ?`, documentID).Scan(&id, &name)
	switch {
	case err == sql.ErrNoRows:
		dec = Decision{Allowed: false, Reason: "no_registrado"}
	case err != nil:
		return Decision{}, err
	default:
		memberID = sql.NullInt64{Int64: id, Valid: true}
		dec = d.evaluate(id, name)
	}

	d.logAttempt(documentID, memberID, dec)
	return dec, nil
}

func (d *Decider) evaluate(memberID int64, name string) Decision {
	var endsAt string
	var frozen int
	err := d.db.QueryRow(
		`SELECT ends_at, frozen FROM memberships WHERE member_id = ? ORDER BY ends_at DESC LIMIT 1`,
		memberID,
	).Scan(&endsAt, &frozen)
	if err == sql.ErrNoRows {
		return Decision{Allowed: false, Reason: "sin_membresia", MemberName: name}
	}
	if err != nil {
		return Decision{Allowed: false, Reason: "error", MemberName: name}
	}
	if frozen == 1 {
		return Decision{Allowed: false, Reason: "congelada", MemberName: name, EndsAt: endsAt}
	}
	end, perr := time.ParseInLocation(dateLayout, endsAt, time.Local)
	if perr != nil {
		return Decision{Allowed: false, Reason: "fecha_invalida", MemberName: name}
	}
	limit := end.AddDate(0, 0, d.GraceDays+1) // válido durante todo el día de vencimiento + gracia
	if time.Now().Before(limit) {
		return Decision{Allowed: true, Reason: "vigente", MemberName: name, EndsAt: endsAt}
	}
	return Decision{Allowed: false, Reason: "vencida", MemberName: name, EndsAt: endsAt}
}

func (d *Decider) logAttempt(documentID string, memberID sql.NullInt64, dec Decision) {
	allowed := 0
	if dec.Allowed {
		allowed = 1
	}
	if _, err := d.db.Exec(
		`INSERT INTO access_logs (document_id, member_id, allowed, reason) VALUES (?, ?, ?, ?)`,
		documentID, memberID, allowed, dec.Reason,
	); err != nil {
		log.Printf("access: no se pudo registrar el intento: %v", err)
	}
}
