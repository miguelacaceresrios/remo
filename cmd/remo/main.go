// Command remo arranca el servicio local del gimnasio.
//
// Flujo: la ventana (Wails) y el ESP32 hablan por HTTP con este servicio,
// que decide el ingreso y, si procede, abre el torniquete.
package main

import (
	"log"
	"net/http"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/httpapi"
	"github.com/miguelacaceresrios/remo/internal/store"
	"github.com/miguelacaceresrios/remo/internal/turnstile"
)

func main() {
	st, err := store.Open("remo.db")
	if err != nil {
		log.Fatalf("abrir base de datos: %v", err)
	}
	defer st.Close()

	if err := st.Migrate(); err != nil {
		log.Fatalf("migrar esquema: %v", err)
	}

	// v0.1: torniquete simulado (sin hardware). En v0.2 se cambia por ESP32.
	ts := turnstile.NewSimulated()
	decider := access.NewDecider(st.DB)
	srv := httpapi.New(decider, ts)

	const addr = "127.0.0.1:8787"
	log.Printf("Remo escuchando en http://%s", addr)
	if err := http.ListenAndServe(addr, srv.Routes()); err != nil {
		log.Fatalf("servidor: %v", err)
	}
}
