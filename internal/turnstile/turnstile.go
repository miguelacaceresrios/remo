// Package turnstile controla el torniquete. En v0.1 solo existe el simulado; el
// control por ESP32 llega en v0.2 (ver firmware/esp32).
package turnstile

import "log"

// Turnstile da un único pulso de apertura por llamada.
type Turnstile interface {
	Open() error
	Name() string
}

// Simulated escribe el pulso en el registro, para trabajar sin hardware.
type Simulated struct{}

func (Simulated) Open() error {
	log.Println("torniquete simulado: pulso de apertura")
	return nil
}

func (Simulated) Name() string { return "simulado" }
