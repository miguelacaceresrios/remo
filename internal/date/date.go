// Package date maneja días de calendario, sin hora ni zona.
//
// Las vigencias son días ("vence el 5 de enero"), no instantes: guardarlas con
// hora hace que un vencimiento se corra según la zona del equipo.
package date

import (
	"fmt"
	"time"
)

const layout = "2006-01-02"

// Date es un día en formato YYYY-MM-DD, así que se ordena comparando texto.
type Date string

func Of(t time.Time) Date { return Date(t.Format(layout)) }

func Parse(s string) (Date, error) {
	if _, err := time.Parse(layout, s); err != nil {
		return "", fmt.Errorf("fecha inválida %q: se espera AAAA-MM-DD", s)
	}
	return Date(s), nil
}

func (d Date) time() time.Time {
	t, err := time.Parse(layout, string(d))
	if err != nil {
		panic("date: valor inválido " + string(d)) // solo se construye con Of o Parse
	}
	return t
}

func (d Date) AddDays(n int) Date { return Of(d.time().AddDate(0, 0, n)) }

// DaysUntil devuelve los días de d a other (negativo si other es anterior).
func (d Date) DaysUntil(other Date) int { return int(other.time().Sub(d.time()).Hours() / 24) }

// MonthsEnd devuelve el último día cubierto por n meses que empiezan en d.
// Del 5 de enero, un mes llega al 4 de febrero, y la siguiente empieza el 5.
// Si el mes final no tiene ese día (31 de enero + 1 mes), cubre hasta fin de mes.
func (d Date) MonthsEnd(n int) Date {
	t := d.time()
	lastOfTarget := time.Date(t.Year(), t.Month()+time.Month(n)+1, 0, 0, 0, 0, 0, time.UTC)
	if t.Day() > lastOfTarget.Day() {
		return Of(lastOfTarget)
	}
	return Of(time.Date(t.Year(), t.Month()+time.Month(n), t.Day()-1, 0, 0, 0, 0, time.UTC))
}

// Bounds devuelve el inicio de d y del día siguiente en la zona dada.
func (d Date) Bounds(loc *time.Location) (from, to time.Time) {
	t := d.time()
	from = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	return from, time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
}
