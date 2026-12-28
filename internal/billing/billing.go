// Package billing maneja la caja. Un pago nunca se borra ni se edita: se anula
// con motivo y usuario (R5), y la anulación cuenta en la caja del día en que se hace.
package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/store"
)

var Methods = []string{"efectivo", "transferencia", "tarjeta"}

var (
	ErrAmount        = errors.New("el valor debe ser mayor que cero")
	ErrMethod        = errors.New("elige cómo pagó")
	ErrReason        = errors.New("escribe el motivo")
	ErrNotFound      = errors.New("ese pago no existe")
	ErrAlreadyVoided = errors.New("ese pago ya estaba anulado")
)

type Payment struct {
	ID           int64  `json:"id"`
	MemberID     int64  `json:"member_id"`
	MemberName   string `json:"member_name"`
	MembershipID int64  `json:"membership_id,omitempty"`
	PlanName     string `json:"plan_name"`
	Amount       int64  `json:"amount"`
	Method       string `json:"method"`
	PaidAt       string `json:"paid_at"` // UTC
	User         string `json:"user"`
	VoidedAt     string `json:"voided_at,omitempty"`
	VoidedBy     string `json:"voided_by,omitempty"`
	VoidReason   string `json:"void_reason,omitempty"`
}

// Record guarda un pago dentro de la transacción de quien vende.
func Record(ctx context.Context, tx *sql.Tx, now time.Time, userID, memberID, membershipID, amount int64, method string) error {
	if amount <= 0 {
		return ErrAmount
	}
	if !slices.Contains(Methods, method) {
		return ErrMethod
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO payments (member_id, membership_id, amount, method, paid_at, user_id) VALUES (?, ?, ?, ?, ?, ?)`,
		memberID, membershipID, amount, method, store.Stamp(now), userID)
	return err
}

func Void(ctx context.Context, tx *sql.Tx, now time.Time, userID, paymentID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrReason
	}
	var amount int64
	var voided bool
	err := tx.QueryRowContext(ctx, `SELECT amount, voided_at IS NOT NULL FROM payments WHERE id = ?`, paymentID).Scan(&amount, &voided)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case voided:
		return ErrAlreadyVoided
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payments SET voided_at = ?, voided_by = ?, void_reason = ? WHERE id = ?`,
		store.Stamp(now), userID, reason, paymentID); err != nil {
		return err
	}
	return store.Audit(ctx, tx, now, userID, "anular_pago", fmt.Sprintf("pago %d por $%d: %s", paymentID, amount, reason))
}

const selectPayments = `
SELECT p.id, p.member_id, m.full_name, COALESCE(p.membership_id, 0), COALESCE(s.plan_name, ''), p.amount, p.method, p.paid_at,
       COALESCE(u.username, ''), COALESCE(p.voided_at, ''), COALESCE(v.username, ''), COALESCE(p.void_reason, '')
FROM payments p
JOIN members m ON m.id = p.member_id
LEFT JOIN memberships s ON s.id = p.membership_id
LEFT JOIN users u ON u.id = p.user_id
LEFT JOIN users v ON v.id = p.voided_by
`

func query(ctx context.Context, db *sql.DB, where string, args ...any) ([]Payment, error) {
	rows, err := db.QueryContext(ctx, selectPayments+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Payment{}
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.MemberID, &p.MemberName, &p.MembershipID, &p.PlanName, &p.Amount, &p.Method, &p.PaidAt,
			&p.User, &p.VoidedAt, &p.VoidedBy, &p.VoidReason); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func ByMember(ctx context.Context, db *sql.DB, memberID int64) ([]Payment, error) {
	return query(ctx, db, `WHERE p.member_id = ? ORDER BY p.id DESC`, memberID)
}

// Day es la caja de un día.
type Day struct {
	Date     date.Date        `json:"date"`
	Received []Payment        `json:"received"` // pagos recibidos ese día, incluidos los que se anularon después
	Voided   []Payment        `json:"voided"`   // anulaciones hechas ese día, de cualquier fecha
	ByMethod map[string]int64 `json:"by_method"`
	Total    int64            `json:"total"`
}

// DayReport cuadra la caja como un libro: lo recibido ese día menos lo anulado ese
// día. Así, anular hoy un pago de ayer no cambia una caja que ya se cerró.
func DayReport(ctx context.Context, db *sql.DB, day date.Date, loc *time.Location) (Day, error) {
	from, to := day.Bounds(loc)
	report := Day{Date: day, ByMethod: map[string]int64{}}
	var err error
	if report.Received, err = query(ctx, db, `WHERE p.paid_at >= ? AND p.paid_at < ? ORDER BY p.id`, store.Stamp(from), store.Stamp(to)); err != nil {
		return report, err
	}
	if report.Voided, err = query(ctx, db, `WHERE p.voided_at >= ? AND p.voided_at < ? ORDER BY p.voided_at`, store.Stamp(from), store.Stamp(to)); err != nil {
		return report, err
	}
	for _, m := range Methods {
		report.ByMethod[m] = 0
	}
	for _, p := range report.Received {
		report.ByMethod[p.Method] += p.Amount
		report.Total += p.Amount
	}
	for _, p := range report.Voided {
		report.ByMethod[p.Method] -= p.Amount
		report.Total -= p.Amount
	}
	return report, nil
}
