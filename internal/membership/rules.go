// Package membership maneja planes y mensualidades. Este archivo tiene las reglas,
// sin base de datos; service.go las aplica.
package membership

import (
	"errors"

	"github.com/miguelacaceresrios/remo/internal/date"
)

type Kind string

const (
	Months   Kind = "mes"
	Days     Kind = "dias"
	Sessions Kind = "sesiones"
)

type Plan struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"` // COP, entero
	Kind      Kind   `json:"kind"`
	Quantity  int    `json:"quantity"`   // meses, días o entradas
	ValidDays int    `json:"valid_days"` // plazo para gastar las entradas
	Active    bool   `json:"active"`
}

var ErrPlan = errors.New("revisa el plan: nombre, precio y duración")

func (p Plan) Validate() error {
	ok := p.Name != "" && p.Price >= 0 && p.Price <= 100_000_000 && p.Quantity > 0
	switch p.Kind {
	case Months:
		ok = ok && p.Quantity <= 36
	case Days:
		ok = ok && p.Quantity <= 1000
	case Sessions:
		ok = ok && p.Quantity <= 1000 && p.ValidDays > 0 && p.ValidDays <= 1000
	default:
		ok = false
	}
	if !ok {
		return ErrPlan
	}
	return nil
}

// Period es la vigencia de una mensualidad que empieza en start, ambos días incluidos.
func (p Plan) End(start date.Date) date.Date {
	switch p.Kind {
	case Months:
		return start.MonthsEnd(p.Quantity)
	case Sessions:
		return start.AddDays(p.ValidDays - 1)
	default:
		return start.AddDays(p.Quantity - 1)
	}
}

type Membership struct {
	ID            int64      `json:"id"`
	MemberID      int64      `json:"member_id"`
	PlanName      string     `json:"plan_name"`
	Price         int64      `json:"price"`
	Paid          int64      `json:"paid"`
	StartsAt      date.Date  `json:"starts_at"`
	EndsAt        date.Date  `json:"ends_at"`
	SessionsTotal *int       `json:"sessions_total,omitempty"`
	SessionsUsed  int        `json:"sessions_used"`
	FrozenOn      *date.Date `json:"frozen_on,omitempty"`
	Cancelled     bool       `json:"cancelled"`
	CancelReason  string     `json:"cancel_reason,omitempty"`
}

func (m Membership) sessionsLeft() bool {
	return m.SessionsTotal == nil || m.SessionsUsed < *m.SessionsTotal
}

// NextStart es cuándo empieza una mensualidad comprada hoy: hoy mismo, o el día
// siguiente al último vencimiento. Pagar antes no quita días.
func NextStart(all []Membership, today date.Date) date.Date {
	start := today
	for _, m := range all {
		// Una tiquetera ya gastada no obliga a esperar a que venza su plazo.
		if m.Cancelled || !m.sessionsLeft() {
			continue
		}
		if m.EndsAt >= start {
			start = m.EndsAt.AddDays(1)
		}
	}
	return start
}

type Reason string

const (
	Valid        Reason = "vigente"
	InGrace      Reason = "gracia"
	Expired      Reason = "vencida"
	Frozen       Reason = "congelada"
	NoSessions   Reason = "sin_entradas"
	NotStarted   Reason = "por_empezar"
	NoMembership Reason = "sin_mensualidad"
)

// Evaluate decide si un socio pasa hoy y con qué mensualidad (R1, R3, R4 y R6).
// usedToday: ya entró hoy gastando una entrada, así que volver no gasta otra.
// La mensualidad devuelta es la que explica la decisión, también cuando no pasa.
func Evaluate(all []Membership, today date.Date, graceDays int, usedToday bool) (Reason, *Membership) {
	var grace, spent, future, last *Membership
	for i := range all {
		m := &all[i]
		if m.Cancelled {
			continue
		}
		if m.FrozenOn != nil {
			return Frozen, m // una congelación detiene todo hasta que se levante
		}
	}
	for i := range all {
		m := &all[i]
		switch {
		case m.Cancelled:
		case m.StartsAt > today:
			if future == nil || m.StartsAt < future.StartsAt {
				future = m
			}
		case !m.sessionsLeft() && !(usedToday && m.EndsAt >= today):
			if spent == nil || m.EndsAt > spent.EndsAt {
				spent = m
			}
		case m.EndsAt >= today:
			return Valid, m
		case m.EndsAt.AddDays(graceDays) >= today:
			if grace == nil || m.EndsAt > grace.EndsAt {
				grace = m
			}
		default:
			if last == nil || m.EndsAt > last.EndsAt {
				last = m
			}
		}
	}
	switch {
	case grace != nil:
		return InGrace, grace
	case spent != nil && (last == nil || spent.EndsAt >= last.EndsAt):
		return NoSessions, spent
	case future != nil:
		return NotStarted, future
	case last != nil:
		return Expired, last
	default:
		return NoMembership, nil
	}
}

func (r Reason) Allows() bool { return r == Valid || r == InGrace }
