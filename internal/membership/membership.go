// Package membership modela planes y vigencias.
package membership

import "time"

// Plan es una modalidad del catálogo. Kind: "mes" | "dias" | "sesiones" (R6).
type Plan struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Price int    `json:"price"` // COP, entero
	Kind  string `json:"kind"`
}

// Membership es un plan asignado a un socio con su vigencia.
type Membership struct {
	ID       int64  `json:"id"`
	MemberID int64  `json:"member_id"`
	PlanID   int64  `json:"plan_id"`
	StartsAt string `json:"starts_at"` // YYYY-MM-DD
	EndsAt   string `json:"ends_at"`   // YYYY-MM-DD
	Frozen   bool   `json:"frozen"`    // congelación / pausa (R4)
}

const dateLayout = "2006-01-02"

// ActiveOn indica si la membresía está vigente en la fecha dada, con graceDays
// de gracia tras el vencimiento (R1, R3). Una membresía congelada nunca está activa.
func (m Membership) ActiveOn(day time.Time, graceDays int) bool {
	if m.Frozen {
		return false
	}
	end, err := time.ParseInLocation(dateLayout, m.EndsAt, time.Local)
	if err != nil {
		return false
	}
	limit := end.AddDate(0, 0, graceDays+1)
	return day.Before(limit)
}
