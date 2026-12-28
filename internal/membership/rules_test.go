package membership

import (
	"testing"

	"github.com/miguelacaceresrios/remo/internal/date"
)

const today = date.Date("2026-03-10")

func ptr[T any](v T) *T { return &v }

func between(from, to date.Date) Membership { return Membership{StartsAt: from, EndsAt: to} }

func TestEvaluate(t *testing.T) {
	cancelled := between("2026-03-01", "2026-03-31")
	cancelled.Cancelled = true
	frozen := between("2026-03-01", "2026-03-31")
	frozen.FrozenOn = ptr(date.Date("2026-03-05"))
	sessions := func(used int) Membership {
		m := between("2026-03-01", "2026-03-31")
		m.SessionsTotal, m.SessionsUsed = ptr(10), used
		return m
	}

	cases := []struct {
		name      string
		all       []Membership
		grace     int
		usedToday bool
		want      Reason
	}{
		{"sin nada", nil, 0, false, NoMembership},
		{"vigente", []Membership{between("2026-03-01", "2026-03-31")}, 0, false, Valid},
		{"vence hoy y todavía entra", []Membership{between("2026-02-11", today)}, 0, false, Valid},
		{"empieza hoy", []Membership{between(today, "2026-04-09")}, 0, false, Valid},
		{"venció ayer", []Membership{between("2026-02-10", "2026-03-09")}, 0, false, Expired},
		{"en gracia", []Membership{between("2026-02-10", "2026-03-08")}, 2, false, InGrace},
		{"pasó la gracia", []Membership{between("2026-02-10", "2026-03-07")}, 2, false, Expired},
		{"solo tiene una futura", []Membership{between("2026-04-01", "2026-04-30")}, 0, false, NotStarted},
		{"vigente con otra futura", []Membership{between("2026-04-01", "2026-04-30"), between("2026-03-01", "2026-03-31")}, 0, false, Valid},
		{"anulada", []Membership{cancelled}, 0, false, NoMembership},
		{"congelada", []Membership{frozen}, 0, false, Frozen},
		{"congelada aunque pagó otra", []Membership{frozen, between("2026-04-01", "2026-04-30")}, 0, false, Frozen},
		{"le quedan entradas", []Membership{sessions(9)}, 0, false, Valid},
		{"gastó las entradas", []Membership{sessions(10)}, 0, false, NoSessions},
		{"gastó la última hoy y vuelve", []Membership{sessions(10)}, 0, true, Valid},
		{"gastó las entradas y compró un mes", []Membership{sessions(10), between(today, "2026-04-09")}, 0, false, Valid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, _ := Evaluate(c.all, today, c.grace, c.usedToday); got != c.want {
				t.Errorf("Evaluate = %s, se esperaba %s", got, c.want)
			}
		})
	}
}

func TestNextStart(t *testing.T) {
	spent := between("2026-03-01", "2026-04-30")
	spent.SessionsTotal, spent.SessionsUsed = ptr(5), 5
	cancelled := between("2026-03-01", "2026-12-31")
	cancelled.Cancelled = true

	cases := []struct {
		name string
		all  []Membership
		want date.Date
	}{
		{"primera vez", nil, today},
		{"pagar antes no quita días", []Membership{between("2026-02-16", "2026-03-15")}, "2026-03-16"},
		{"vence hoy", []Membership{between("2026-02-11", today)}, "2026-03-11"},
		{"volvió después de vencer", []Membership{between("2026-01-01", "2026-01-31")}, today},
		{"ya tenía dos pagadas", []Membership{between("2026-03-01", "2026-03-31"), between("2026-04-01", "2026-04-30")}, "2026-05-01"},
		{"tiquetera gastada", []Membership{spent}, today},
		{"las anuladas no cuentan", []Membership{cancelled}, today},
	}
	for _, c := range cases {
		if got := NextStart(c.all, today); got != c.want {
			t.Errorf("%s: %s, se esperaba %s", c.name, got, c.want)
		}
	}
}

func TestPlanEnd(t *testing.T) {
	cases := []struct {
		plan Plan
		want date.Date
	}{
		{Plan{Kind: Months, Quantity: 1}, "2026-04-09"},
		{Plan{Kind: Months, Quantity: 12}, "2027-03-09"},
		{Plan{Kind: Days, Quantity: 1}, today},
		{Plan{Kind: Days, Quantity: 15}, "2026-03-24"},
		{Plan{Kind: Sessions, Quantity: 10, ValidDays: 30}, "2026-04-08"},
	}
	for _, c := range cases {
		if got := c.plan.End(today); got != c.want {
			t.Errorf("%v = %s, se esperaba %s", c.plan, got, c.want)
		}
	}
}
