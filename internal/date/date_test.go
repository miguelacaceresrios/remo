package date

import "testing"

func TestMonthsEnd(t *testing.T) {
	cases := []struct {
		start  Date
		months int
		want   Date
	}{
		{"2026-01-05", 1, "2026-02-04"},
		{"2026-01-01", 1, "2026-01-31"},
		{"2026-01-31", 1, "2026-02-28"}, // febrero no tiene 31
		{"2028-01-30", 1, "2028-02-29"}, // bisiesto
		{"2026-01-28", 1, "2026-02-27"},
		{"2026-11-15", 3, "2027-02-14"},
		{"2026-03-31", 12, "2027-03-30"},
		{"2028-02-29", 12, "2029-02-28"},
	}
	for _, c := range cases {
		if got := c.start.MonthsEnd(c.months); got != c.want {
			t.Errorf("%s + %d meses = %s, se esperaba %s", c.start, c.months, got, c.want)
		}
	}
}

// Renovar mes a mes nunca deja huecos ni regala más de lo que tiene el mes.
func TestMonthsEndNeverSkipsDays(t *testing.T) {
	for d := Date("2026-01-01"); d < "2028-12-31"; d = d.AddDays(1) {
		days := d.DaysUntil(d.MonthsEnd(1)) + 1
		if days < 28 || days > 31 {
			t.Fatalf("un mes desde %s cubre %d días", d, days)
		}
	}
}

func TestParse(t *testing.T) {
	for _, bad := range []string{"", "2026-02-30", "05/01/2026", "2026-1-5"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) debía fallar", bad)
		}
	}
}
