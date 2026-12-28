package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/auth"
	"github.com/miguelacaceresrios/remo/internal/billing"
	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/membership"
	"github.com/miguelacaceresrios/remo/internal/store"
)

// --- Sesión ---

func (s *Server) session(w http.ResponseWriter, r *http.Request, user auth.User) error {
	setup, err := s.Auth.NeedsSetup(r.Context())
	if err != nil {
		return err
	}
	resp := map[string]any{"needs_setup": setup, "today": date.Of(s.Now())}
	if user.ID != 0 {
		resp["user"] = user
	}
	return writeJSON(w, http.StatusOK, resp)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	var c credentials
	if err := read(r, &c); err != nil {
		return err
	}
	if err := s.Auth.Setup(r.Context(), c.Username, c.Password); err != nil {
		return err
	}
	return s.enter(w, r, c)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	var c credentials
	if err := read(r, &c); err != nil {
		return err
	}
	return s.enter(w, r, c)
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, c credentials) error {
	token, user, err := s.Auth.Login(r.Context(), c.Username, c.Password)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		MaxAge: int(auth.SessionLifetime.Seconds()),
	})
	return writeJSON(w, http.StatusOK, user)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	if c, err := r.Cookie(cookieName); err == nil {
		s.Auth.Logout(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", HttpOnly: true, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Ingreso ---

func (s *Server) tryAccess(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	var req struct {
		DocumentID string `json:"document_id"`
	}
	if err := read(r, &req); err != nil {
		return err
	}
	entry, err := s.Gate.Try(r.Context(), req.DocumentID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, entry)
}

func (s *Server) openGate(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := read(r, &req); err != nil {
		return err
	}
	entry, err := s.Gate.Open(r.Context(), user.ID, req.Reason)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, entry)
}

func (s *Server) accessDay(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	day, err := s.queryDate(r)
	if err != nil {
		return err
	}
	entries, err := s.Gate.Day(r.Context(), day)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, entries)
}

// accessStream avisa cada ingreso a la ventana apenas ocurre (Server-Sent Events).
func (s *Server) accessStream(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	entries, cancel := s.Gate.Subscribe()
	defer cancel()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return nil //nolint:nilerr // la ventana ya se fue
	}
	for {
		select {
		case <-r.Context().Done():
			return nil
		case e := <-entries:
			data, err := json.Marshal(e)
			if err != nil {
				return nil //nolint:nilerr // no hay cómo responder un error a mitad del flujo
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil {
				return nil //nolint:nilerr // la ventana ya se fue
			}
		}
	}
}

// --- Socios ---

func (s *Server) searchMembers(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	list, err := member.Search(r.Context(), s.DB, r.URL.Query().Get("q"), 50)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) saveMember(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req struct {
		DocumentID string `json:"document_id"`
		FullName   string `json:"full_name"`
		Phone      string `json:"phone"`
		Notes      string `json:"notes"`
	}
	if err := read(r, &req); err != nil {
		return err
	}
	m := member.Member{DocumentID: req.DocumentID, FullName: req.FullName, Phone: req.Phone, Notes: req.Notes}
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		m.ID, status = id, http.StatusOK
	}
	err := store.Tx(r.Context(), s.DB, func(tx *sql.Tx) error {
		var err error
		if m, err = member.Save(r.Context(), tx, s.Now(), m); err != nil {
			return err
		}
		return store.Audit(r.Context(), tx, s.Now(), user.ID, "guardar_socio", fmt.Sprintf("socio %d", m.ID))
	})
	if err != nil {
		return err
	}
	return writeJSON(w, status, m)
}

func (s *Server) getMember(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	m, err := member.Get(ctx, s.DB, id)
	if err != nil {
		return err
	}
	memberships, err := membership.ByMember(ctx, s.DB, id)
	if err != nil {
		return err
	}
	payments, err := billing.ByMember(ctx, s.DB, id)
	if err != nil {
		return err
	}
	entries, err := s.Gate.ByMember(ctx, id, 20)
	if err != nil {
		return err
	}
	grace, err := access.GraceDays(ctx, s.DB)
	if err != nil {
		return err
	}
	today := date.Of(s.Now())
	reason, current := membership.Evaluate(memberships, today, grace, false)
	return writeJSON(w, http.StatusOK, map[string]any{
		"member": m, "memberships": memberships, "payments": payments, "entries": entries,
		"status": reason, "allowed": reason.Allows(), "current": current,
		"next_start": membership.NextStart(memberships, today),
	})
}

const maxPhoto = 8 << 20

var (
	errPhoto   = errors.New("la foto debe ser JPG, PNG o WebP y pesar menos de 8 MB")
	photoTypes = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}
	photoName  = regexp.MustCompile(`^[0-9]+-[A-Z2-7]+\.(jpg|png|webp)$`)
)

func (s *Server) savePhoto(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhoto))
	if err != nil {
		return errPhoto
	}
	ext, ok := photoTypes[http.DetectContentType(data)] // por contenido, no por lo que diga el navegador
	if !ok {
		return errPhoto
	}
	old, err := member.Get(r.Context(), s.DB, id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Photos, 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf("%d-%s%s", id, rand.Text(), ext)
	if err := os.WriteFile(filepath.Join(s.Photos, name), data, 0o600); err != nil {
		return err
	}
	if err := store.Tx(r.Context(), s.DB, func(tx *sql.Tx) error { return member.SetPhoto(r.Context(), tx, id, name) }); err != nil {
		_ = os.Remove(filepath.Join(s.Photos, name))
		return err
	}
	if photoName.MatchString(old.Photo) {
		_ = os.Remove(filepath.Join(s.Photos, old.Photo)) // si falla solo queda un archivo de más
	}
	return writeJSON(w, http.StatusOK, map[string]string{"photo": name})
}

func (s *Server) photo(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	name := r.PathValue("file")
	if !photoName.MatchString(name) {
		http.NotFound(w, r)
		return nil
	}
	http.ServeFile(w, r, filepath.Join(s.Photos, name))
	return nil
}

// --- Mensualidades y caja ---

func (s *Server) sell(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var sale membership.Sale
	if err := read(r, &sale); err != nil {
		return err
	}
	var m membership.Membership
	err := store.Tx(r.Context(), s.DB, func(tx *sql.Tx) (err error) {
		m, err = membership.Sell(r.Context(), tx, s.Now(), user.ID, sale)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, m)
}

func (s *Server) pay(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req struct {
		Amount int64  `json:"amount"`
		Method string `json:"method"`
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := read(r, &req); err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return membership.Pay(ctx, tx, s.Now(), user.ID, id, req.Amount, req.Method)
	})
}

func (s *Server) freeze(w http.ResponseWriter, r *http.Request, user auth.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return membership.Freeze(ctx, tx, s.Now(), user.ID, id)
	})
}

func (s *Server) unfreeze(w http.ResponseWriter, r *http.Request, user auth.User) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return membership.Unfreeze(ctx, tx, s.Now(), user.ID, id)
	})
}

type reasonRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req reasonRequest
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := read(r, &req); err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return membership.Cancel(ctx, tx, s.Now(), user.ID, id, req.Reason)
	})
}

func (s *Server) voidPayment(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req reasonRequest
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := read(r, &req); err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return billing.Void(ctx, tx, s.Now(), user.ID, id, req.Reason)
	})
}

func (s *Server) cash(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	day, err := s.queryDate(r)
	if err != nil {
		return err
	}
	report, err := billing.DayReport(r.Context(), s.DB, day, s.Now().Location())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, report)
}

// --- Planes, ajustes y usuarios ---

func (s *Server) plans(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	list, err := membership.Plans(r.Context(), s.DB)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) savePlan(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var p membership.Plan
	if err := read(r, &p); err != nil {
		return err
	}
	p.ID = 0
	if r.Method == http.MethodPut {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		p.ID = id
	}
	err := store.Tx(r.Context(), s.DB, func(tx *sql.Tx) (err error) {
		p, err = membership.SavePlan(r.Context(), tx, s.Now(), user.ID, p)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

type settings struct {
	GraceDays int `json:"grace_days"`
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	days, err := access.GraceDays(r.Context(), s.DB)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, settings{days})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req settings
	if err := read(r, &req); err != nil {
		return err
	}
	return s.change(w, r, func(ctx context.Context, tx *sql.Tx) error {
		return access.SetGraceDays(ctx, tx, s.Now(), user.ID, req.GraceDays)
	})
}

func (s *Server) users(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	list, err := s.Auth.Users(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

type userRequest struct {
	Username string    `json:"username"`
	Password string    `json:"password"`
	Role     auth.Role `json:"role"`
	Active   bool      `json:"active"`
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req userRequest
	if err := read(r, &req); err != nil {
		return err
	}
	if err := s.Auth.Create(r.Context(), user.ID, req.Username, req.Password, req.Role); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var req userRequest
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := read(r, &req); err != nil {
		return err
	}
	if err := s.Auth.Update(r.Context(), user.ID, auth.User{ID: id, Role: req.Role, Active: req.Active}, req.Password); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
