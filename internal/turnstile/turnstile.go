// Package turnstile controla el torniquete. En v0.1 hay una implementación
// simulada (sin hardware) y el esqueleto del control por ESP32 para v0.2.
package turnstile

import (
	"errors"
	"log"
)

// Turnstile es cualquier torniquete que Remo pueda abrir.
type Turnstile interface {
	// Open da un único pulso de apertura. Debe ser seguro llamarla; el
	// control de "una sola apertura por intento" vive aguas arriba.
	Open() error
	Name() string
}

// Simulated imprime el pulso en el log. Útil para desarrollar sin hardware.
type Simulated struct{}

func NewSimulated() *Simulated { return &Simulated{} }

func (s *Simulated) Open() error {
	log.Println("[torniquete:simulado] pulso de apertura")
	return nil
}

func (s *Simulated) Name() string { return "simulado" }

// ErrNotImplemented lo devuelve el control real mientras no esté listo.
var ErrNotImplemented = errors.New("torniquete esp32: pendiente (v0.2)")
