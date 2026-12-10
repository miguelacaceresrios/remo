// Package httpapi expone el servicio local con el que hablan la ventana (Wails)
// y el ESP32. Atiende un intento de ingreso a la vez, sin reintentos de apertura.
package httpapi

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/turnstile"
)

type Server struct {
	decider *access.Decider
	ts      turnstile.Turnstile
	mu      sync.Mutex // serializa los intentos: uno a la vez
}

func New(d *access.Decider, ts turnstile.Turnstile) *Server {
	return &Server{decider: d, ts: ts}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /access", s.handleAccess)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

type accessRequest struct {
	DocumentID string `json:"document_id"`
}

type accessResponse struct {
	access.Decision
	Opened bool `json:"opened"`
}

func (s *Server) handleAccess(w http.ResponseWriter, r *http.Request) {
	var req accessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DocumentID == "" {
		http.Error(w, "document_id requerido", http.StatusBadRequest)
		return
	}

	// Un intento a la vez: descartamos solapamientos en lugar de encolar.
	if !s.mu.TryLock() {
		http.Error(w, "ocupado", http.StatusTooManyRequests)
		return
	}
	defer s.mu.Unlock()

	dec, err := s.decider.Decide(req.DocumentID)
	if err != nil {
		http.Error(w, "error interno", http.StatusInternalServerError)
		return
	}

	resp := accessResponse{Decision: dec}
	if dec.Allowed {
		if err := s.ts.Open(); err == nil {
			resp.Opened = true
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
