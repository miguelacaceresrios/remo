// Package httpapi sirve la ventana de Remo y la API con la que habla.
//
// Solo escucha en el propio equipo. Aun así, cualquier página abierta en ese
// navegador puede intentar llamar a 127.0.0.1: por eso se exige sesión, se
// rechazan peticiones de otros orígenes y se revisa el Host.
package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/auth"
	"github.com/miguelacaceresrios/remo/internal/billing"
	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/membership"
	"github.com/miguelacaceresrios/remo/internal/store"
)

const cookieName = "remo_session"

type Server struct {
	DB     *sql.DB
	Auth   *auth.Service
	Gate   *access.Gate
	Now    func() time.Time
	Photos string // carpeta de las fotos
	Web    fs.FS
}

type handler func(w http.ResponseWriter, r *http.Request, user auth.User) error

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	public := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h, "")) }
	staff := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h, auth.Reception)) }
	admin := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h, auth.Admin)) }

	public("GET /api/session", s.session)
	public("POST /api/setup", s.setup)
	public("POST /api/login", s.login)
	staff("POST /api/logout", s.logout)

	staff("POST /api/access", s.tryAccess)
	staff("POST /api/access/open", s.openGate)
	staff("GET /api/access", s.accessDay)
	staff("GET /api/access/stream", s.accessStream)

	staff("GET /api/members", s.searchMembers)
	staff("POST /api/members", s.saveMember)
	staff("GET /api/members/{id}", s.getMember)
	staff("PUT /api/members/{id}", s.saveMember)
	staff("PUT /api/members/{id}/photo", s.savePhoto)
	staff("GET /photos/{file}", s.photo)

	staff("POST /api/memberships", s.sell)
	staff("POST /api/memberships/{id}/payments", s.pay)
	staff("POST /api/memberships/{id}/freeze", s.freeze)
	staff("POST /api/memberships/{id}/unfreeze", s.unfreeze)
	admin("POST /api/memberships/{id}/cancel", s.cancel)

	staff("GET /api/cash", s.cash)
	admin("POST /api/payments/{id}/void", s.voidPayment)

	staff("GET /api/plans", s.plans)
	admin("POST /api/plans", s.savePlan)
	admin("PUT /api/plans/{id}", s.savePlan)

	admin("GET /api/settings", s.settings)
	admin("PUT /api/settings", s.saveSettings)
	admin("GET /api/users", s.users)
	admin("POST /api/users", s.createUser)
	admin("PUT /api/users/{id}", s.updateUser)

	mux.Handle("/", http.FileServerFS(s.Web))
	return protect(mux)
}

func protect(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		// Un dominio ajeno que apunte a 127.0.0.1 (DNS rebinding) llega con otro Host.
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "Remo solo se usa desde este equipo", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		csrf.Handler(next).ServeHTTP(w, r)
	})
}

func (s *Server) wrap(h handler, needs auth.Role) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var user auth.User
		ok := false
		if c, err := r.Cookie(cookieName); err == nil {
			user, ok = s.Auth.UserFor(r.Context(), c.Value)
		}
		switch {
		case needs == "":
		case !ok:
			writeError(w, http.StatusUnauthorized, "entra con tu usuario")
			return
		case needs == auth.Admin && user.Role != auth.Admin:
			writeError(w, http.StatusForbidden, "eso solo lo puede hacer un administrador")
			return
		}
		if err := h(w, r, user); err != nil {
			status := statusFor(err)
			message := err.Error()
			if status == http.StatusInternalServerError {
				log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
				message = "algo falló en Remo; intenta de nuevo"
			}
			writeError(w, status, message)
		}
	})
}

var errBadRequest = errors.New("la solicitud no es válida")

func statusFor(err error) int {
	is := func(targets ...error) bool {
		for _, t := range targets {
			if errors.Is(err, t) {
				return true
			}
		}
		return false
	}
	switch {
	case is(member.ErrNotFound, membership.ErrNotFound, membership.ErrPlanNotFound, billing.ErrNotFound, auth.ErrNotFound):
		return http.StatusNotFound
	case is(auth.ErrCredentials):
		return http.StatusUnauthorized
	case is(auth.ErrThrottled, access.ErrBusy, access.ErrRepeated):
		return http.StatusTooManyRequests
	case is(member.ErrDocumentTaken, membership.ErrCancelled, membership.ErrNotCurrent, membership.ErrAlreadyFrozen, membership.ErrNotFrozen,
		membership.ErrNotLast, billing.ErrAlreadyVoided, auth.ErrTaken, auth.ErrLastAdmin, auth.ErrSetupDone):
		return http.StatusConflict
	case is(errBadRequest, errPhoto, member.ErrDocument, member.ErrName, membership.ErrPlan, membership.ErrOverpaid, billing.ErrAmount, billing.ErrMethod,
		billing.ErrReason, access.ErrReason, access.ErrGrace, auth.ErrUsername, auth.ErrPassword, auth.ErrRole):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("responder: %v", err) // el estado ya se envió: no hay otra respuesta posible
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	_ = writeJSON(w, status, map[string]string{"error": message})
}

func read(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return errBadRequest
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errBadRequest
	}
	return id, nil
}

func (s *Server) queryDate(r *http.Request) (date.Date, error) {
	text := r.URL.Query().Get("date")
	if text == "" {
		return date.Of(s.Now()), nil
	}
	d, err := date.Parse(text)
	if err != nil {
		return "", errBadRequest
	}
	return d, nil
}

// change ejecuta un cambio en una transacción y responde 204.
func (s *Server) change(w http.ResponseWriter, r *http.Request, fn func(context.Context, *sql.Tx) error) error {
	ctx := r.Context()
	if err := store.Tx(ctx, s.DB, func(tx *sql.Tx) error { return fn(ctx, tx) }); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
