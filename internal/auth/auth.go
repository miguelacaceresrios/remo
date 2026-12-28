// Package auth maneja a los operadores: quién usa Remo y qué puede hacer.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/miguelacaceresrios/remo/internal/store"
)

type Role string

const (
	Reception Role = "recepcion"
	Admin     Role = "admin"
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     Role   `json:"role"`
	Active   bool   `json:"active"`
}

var (
	ErrCredentials = errors.New("el usuario o la contraseña no coinciden")
	ErrThrottled   = errors.New("demasiados intentos; espera un minuto")
	ErrUsername    = errors.New("el usuario debe tener entre 3 y 30 caracteres, sin espacios")
	ErrPassword    = errors.New("la contraseña debe tener entre 8 y 72 caracteres")
	ErrRole        = errors.New("ese rol no existe")
	ErrTaken       = errors.New("ya hay un usuario con ese nombre")
	ErrNotFound    = errors.New("ese usuario no existe")
	ErrLastAdmin   = errors.New("tiene que quedar al menos un administrador activo")
	ErrSetupDone   = errors.New("Remo ya tiene usuarios")
)

const (
	SessionLifetime = 12 * time.Hour // un turno largo
	maxFailures     = 5
	throttleWindow  = time.Minute
)

type session struct {
	userID  int64
	expires time.Time
}

type failures struct {
	count int
	since time.Time
}

type Service struct {
	db   *sql.DB
	now  func() time.Time
	cost int

	mu       sync.Mutex
	sessions map[[32]byte]session // en memoria: al reiniciar Remo hay que volver a entrar
	failed   map[string]failures
}

func New(db *sql.DB, now func() time.Time, bcryptCost int) *Service {
	return &Service{db: db, now: now, cost: bcryptCost, sessions: map[[32]byte]session{}, failed: map[string]failures{}}
}

const columns = `SELECT id, username, role, active FROM users `

func scan(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.Role, &u.Active)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}

func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

func (s *Service) hash(password string) (string, error) {
	if len([]rune(password)) < 8 || len(password) > 72 { // 72 bytes es el tope de bcrypt
		return "", ErrPassword
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	return string(h), err
}

// NeedsSetup dice si falta crear el primer administrador.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE password_hash <> ''`).Scan(&n)
	return n == 0, err
}

// Setup crea el primer administrador. Solo funciona una vez.
func (s *Service) Setup(ctx context.Context, username, password string) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	return store.Tx(ctx, s.db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE password_hash <> ''`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupDone
		}
		id, err := insert(ctx, tx, username, hash, Admin)
		if err != nil {
			return err
		}
		return store.Audit(ctx, tx, s.now(), id, "crear_usuario", "primer administrador")
	})
}

func insert(ctx context.Context, tx *sql.Tx, username, hash string, role Role) (int64, error) {
	username = normalize(username)
	if n := len([]rune(username)); n < 3 || n > 30 || strings.ContainsAny(username, " \t") {
		return 0, ErrUsername
	}
	if role != Admin && role != Reception {
		return 0, ErrRole
	}
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE username = ?)`, username).Scan(&taken); err != nil {
		return 0, err
	}
	if taken {
		return 0, ErrTaken
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO users (username, role, password_hash) VALUES (?, ?, ?)`, username, role, hash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Login devuelve el token de la sesión. Aquí solo se guarda su hash.
func (s *Service) Login(ctx context.Context, username, password string) (string, User, error) {
	username = normalize(username)
	if s.throttled(username) {
		return "", User{}, ErrThrottled
	}
	var id int64
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT id, password_hash FROM users WHERE username = ? AND active = 1`, username).Scan(&id, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", User{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		s.fail(username)
		return "", User{}, ErrCredentials
	}

	user, err := scan(s.db.QueryRowContext(ctx, columns+`WHERE id = ?`, id))
	if err != nil {
		return "", User{}, err
	}
	token := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failed, username)
	now := s.now()
	for k, v := range s.sessions {
		if now.After(v.expires) {
			delete(s.sessions, k)
		}
	}
	s.sessions[sha256.Sum256([]byte(token))] = session{userID: id, expires: now.Add(SessionLifetime)}
	return token, user, nil
}

func (s *Service) throttled(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.failed[username]
	return f.count >= maxFailures && s.now().Sub(f.since) < throttleWindow
}

func (s *Service) fail(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, f := range s.failed { // que los nombres inventados no se acumulen
		if now.Sub(f.since) >= throttleWindow {
			delete(s.failed, k)
		}
	}
	f := s.failed[username]
	s.failed[username] = failures{count: f.count + 1, since: now}
}

// UserFor resuelve la sesión. Consulta la base: desactivar a alguien lo saca enseguida.
func (s *Service) UserFor(ctx context.Context, token string) (User, bool) {
	s.mu.Lock()
	ses, ok := s.sessions[sha256.Sum256([]byte(token))]
	s.mu.Unlock()
	if !ok || s.now().After(ses.expires) {
		return User{}, false
	}
	u, err := scan(s.db.QueryRowContext(ctx, columns+`WHERE id = ? AND active = 1`, ses.userID))
	return u, err == nil
}

func (s *Service) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sha256.Sum256([]byte(token)))
}

func (s *Service) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, columns+`ORDER BY active DESC, username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []User{}
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

func (s *Service) Create(ctx context.Context, adminID int64, username, password string, role Role) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	return store.Tx(ctx, s.db, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, username, hash, role)
		if err != nil {
			return err
		}
		return store.Audit(ctx, tx, s.now(), adminID, "crear_usuario", fmt.Sprintf("usuario %d, %s, %s", id, normalize(username), role))
	})
}

// Update cambia el rol, activa o desactiva y, si password no viene vacía, la cambia y cierra sus sesiones.
func (s *Service) Update(ctx context.Context, adminID int64, u User, password string) error {
	if u.Role != Admin && u.Role != Reception {
		return ErrRole
	}
	var hash string
	if password != "" {
		var err error
		if hash, err = s.hash(password); err != nil {
			return err
		}
	}
	err := store.Tx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET role = ?, active = ?, password_hash = CASE WHEN ? = '' THEN password_hash ELSE ? END WHERE id = ?`,
			u.Role, u.Active, hash, hash, u.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND active = 1 AND password_hash <> ''`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return ErrLastAdmin
		}
		detail := fmt.Sprintf("usuario %d, %s, activo=%t", u.ID, u.Role, u.Active)
		if hash != "" {
			detail += ", contraseña nueva"
		}
		return store.Audit(ctx, tx, s.now(), adminID, "cambiar_usuario", detail)
	})
	if err != nil || hash == "" {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.sessions {
		if v.userID == u.ID {
			delete(s.sessions, k)
		}
	}
	return nil
}
