package membership

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/miguelacaceresrios/remo/internal/billing"
	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/store"
)

var (
	ErrNotFound      = errors.New("esa mensualidad no existe")
	ErrPlanNotFound  = errors.New("ese plan no existe o ya no se vende")
	ErrOverpaid      = errors.New("el pago es mayor que lo que debe")
	ErrCancelled     = errors.New("esa mensualidad está anulada")
	ErrNotCurrent    = errors.New("solo se congela una mensualidad vigente")
	ErrAlreadyFrozen = errors.New("ya está congelada")
	ErrNotFrozen     = errors.New("no está congelada")
	ErrNotLast       = errors.New("tiene otra mensualidad después; anula primero la más reciente")
)

const columns = `
SELECT s.id, s.member_id, s.plan_name, s.price,
       (SELECT COALESCE(SUM(amount), 0) FROM payments WHERE membership_id = s.id AND voided_at IS NULL),
       s.starts_at, s.ends_at, s.sessions_total, s.sessions_used, s.frozen_on, s.cancelled_at IS NOT NULL, COALESCE(s.cancel_reason, '')
FROM memberships s `

func scan(row interface{ Scan(...any) error }) (Membership, error) {
	var m Membership
	err := row.Scan(&m.ID, &m.MemberID, &m.PlanName, &m.Price, &m.Paid, &m.StartsAt, &m.EndsAt,
		&m.SessionsTotal, &m.SessionsUsed, &m.FrozenOn, &m.Cancelled, &m.CancelReason)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return m, err
}

// ByMember devuelve todas las mensualidades del socio, la más reciente primero.
func ByMember(ctx context.Context, q member.Querier, memberID int64) ([]Membership, error) {
	rows, err := q.QueryContext(ctx, columns+`WHERE s.member_id = ? ORDER BY s.starts_at DESC, s.id DESC`, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Membership{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func get(ctx context.Context, tx *sql.Tx, id int64) (Membership, error) {
	m, err := scan(tx.QueryRowContext(ctx, columns+`WHERE s.id = ?`, id))
	if err == nil && m.Cancelled {
		err = ErrCancelled
	}
	return m, err
}

type Sale struct {
	MemberID int64  `json:"member_id"`
	PlanID   int64  `json:"plan_id"`
	Paid     int64  `json:"paid"` // puede ser menos que el precio: queda debiendo
	Method   string `json:"method"`
}

// Sell vende un plan y registra lo que pagó. Empieza cuando termina lo que ya tenía.
func Sell(ctx context.Context, tx *sql.Tx, now time.Time, userID int64, sale Sale) (Membership, error) {
	if _, err := member.Get(ctx, tx, sale.MemberID); err != nil {
		return Membership{}, err
	}
	plan, err := scanPlan(tx.QueryRowContext(ctx, planColumns+`WHERE id = ? AND active = 1`, sale.PlanID))
	if err != nil {
		return Membership{}, err
	}
	if sale.Paid > plan.Price {
		return Membership{}, ErrOverpaid
	}
	if sale.Paid < 0 {
		return Membership{}, billing.ErrAmount
	}
	all, err := ByMember(ctx, tx, sale.MemberID)
	if err != nil {
		return Membership{}, err
	}

	start := NextStart(all, date.Of(now))
	var sessions *int
	if plan.Kind == Sessions {
		sessions = &plan.Quantity
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO memberships (member_id, plan_id, plan_name, price, starts_at, ends_at, sessions_total, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sale.MemberID, plan.ID, plan.Name, plan.Price, start, plan.End(start), sessions, store.Stamp(now))
	if err != nil {
		return Membership{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Membership{}, err
	}
	if sale.Paid > 0 {
		if err := billing.Record(ctx, tx, now, userID, sale.MemberID, id, sale.Paid, sale.Method); err != nil {
			return Membership{}, err
		}
	}
	if err := store.Audit(ctx, tx, now, userID, "vender", fmt.Sprintf("mensualidad %d, %s, socio %d, pagó $%d de $%d", id, plan.Name, sale.MemberID, sale.Paid, plan.Price)); err != nil {
		return Membership{}, err
	}
	return get(ctx, tx, id)
}

// Pay abona a lo que falta por pagar de una mensualidad.
func Pay(ctx context.Context, tx *sql.Tx, now time.Time, userID, id, amount int64, method string) error {
	m, err := get(ctx, tx, id)
	if err != nil {
		return err
	}
	if amount > m.Price-m.Paid {
		return ErrOverpaid
	}
	return billing.Record(ctx, tx, now, userID, m.MemberID, id, amount, method)
}

func Freeze(ctx context.Context, tx *sql.Tx, now time.Time, userID, id int64) error {
	m, err := get(ctx, tx, id)
	if err != nil {
		return err
	}
	today := date.Of(now)
	if m.FrozenOn != nil {
		return ErrAlreadyFrozen
	}
	if m.StartsAt > today || m.EndsAt < today {
		return ErrNotCurrent
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memberships SET frozen_on = ? WHERE id = ?`, today, id); err != nil {
		return err
	}
	return store.Audit(ctx, tx, now, userID, "congelar", fmt.Sprintf("mensualidad %d, socio %d", id, m.MemberID))
}

// Unfreeze devuelve los días que estuvo congelada y corre las que ya pagó después.
func Unfreeze(ctx context.Context, tx *sql.Tx, now time.Time, userID, id int64) error {
	m, err := get(ctx, tx, id)
	if err != nil {
		return err
	}
	if m.FrozenOn == nil {
		return ErrNotFrozen
	}
	days := max(0, m.FrozenOn.DaysUntil(date.Of(now)))
	all, err := ByMember(ctx, tx, m.MemberID)
	if err != nil {
		return err
	}
	for _, other := range all {
		start := other.StartsAt
		switch {
		case other.ID == id:
		case !other.Cancelled && other.StartsAt > m.EndsAt:
			start = start.AddDays(days)
		default:
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE memberships SET starts_at = ?, ends_at = ? WHERE id = ?`, start, other.EndsAt.AddDays(days), other.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memberships SET frozen_on = NULL WHERE id = ?`, id); err != nil {
		return err
	}
	return store.Audit(ctx, tx, now, userID, "descongelar", fmt.Sprintf("mensualidad %d, socio %d, %d días devueltos", id, m.MemberID, days))
}

// Cancel anula una mensualidad y todos sus pagos.
func Cancel(ctx context.Context, tx *sql.Tx, now time.Time, userID, id int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return billing.ErrReason
	}
	m, err := get(ctx, tx, id)
	if err != nil {
		return err
	}
	all, err := ByMember(ctx, tx, m.MemberID)
	if err != nil {
		return err
	}
	for _, other := range all {
		if !other.Cancelled && other.StartsAt > m.StartsAt {
			return ErrNotLast // quitar una del medio dejaría un hueco
		}
	}

	rows, err := tx.QueryContext(ctx, `SELECT id FROM payments WHERE membership_id = ? AND voided_at IS NULL`, id)
	if err != nil {
		return err
	}
	var payments []int64
	for rows.Next() {
		var p int64
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return err
		}
		payments = append(payments, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, p := range payments {
		if err := billing.Void(ctx, tx, now, userID, p, reason); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memberships SET cancelled_at = ?, cancel_reason = ?, frozen_on = NULL WHERE id = ?`, store.Stamp(now), reason, id); err != nil {
		return err
	}
	return store.Audit(ctx, tx, now, userID, "anular_mensualidad", fmt.Sprintf("mensualidad %d, socio %d: %s", id, m.MemberID, reason))
}

const planColumns = `SELECT id, name, price, kind, quantity, valid_days, active FROM plans `

func scanPlan(row interface{ Scan(...any) error }) (Plan, error) {
	var p Plan
	err := row.Scan(&p.ID, &p.Name, &p.Price, &p.Kind, &p.Quantity, &p.ValidDays, &p.Active)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrPlanNotFound
	}
	return p, err
}

func Plans(ctx context.Context, db *sql.DB) ([]Plan, error) {
	rows, err := db.QueryContext(ctx, planColumns+`ORDER BY active DESC, price, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// SavePlan crea o cambia un plan. Lo ya vendido conserva su nombre, precio y fechas.
func SavePlan(ctx context.Context, tx *sql.Tx, now time.Time, userID int64, p Plan) (Plan, error) {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	if p.Kind != Sessions {
		p.ValidDays = 0
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	var res sql.Result
	var err error
	if p.ID == 0 {
		res, err = tx.ExecContext(ctx, `INSERT INTO plans (name, price, kind, quantity, valid_days, active) VALUES (?, ?, ?, ?, ?, ?)`,
			p.Name, p.Price, p.Kind, p.Quantity, p.ValidDays, p.Active)
		if err == nil {
			p.ID, err = res.LastInsertId()
		}
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE plans SET name = ?, price = ?, kind = ?, quantity = ?, valid_days = ?, active = ? WHERE id = ?`,
			p.Name, p.Price, p.Kind, p.Quantity, p.ValidDays, p.Active, p.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				err = ErrPlanNotFound
			}
		}
	}
	if err != nil {
		return p, err
	}
	return p, store.Audit(ctx, tx, now, userID, "guardar_plan", fmt.Sprintf("plan %d, %s, $%d", p.ID, p.Name, p.Price))
}
