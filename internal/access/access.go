// Package access atiende los ingresos: decide, abre una sola vez y deja el registro.
package access

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miguelacaceresrios/remo/internal/date"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/membership"
	"github.com/miguelacaceresrios/remo/internal/store"
	"github.com/miguelacaceresrios/remo/internal/turnstile"
)

const (
	NotRegistered  membership.Reason = "no_registrado"
	ManualOpen     membership.Reason = "apertura_manual"
	TurnstileFault membership.Reason = "falla_torniquete"
)

var (
	ErrBusy     = errors.New("hay otro ingreso en curso")
	ErrRepeated = errors.New("esa cédula acaba de pasar")
	ErrReason   = errors.New("escribe por qué abres")
	ErrGrace    = errors.New("los días de gracia van de 0 a 30")
)

// RepeatWindow: la misma cédula dentro de este tiempo es la misma persona
// oprimiendo dos veces, no un segundo ingreso.
const RepeatWindow = 5 * time.Second

type Entry struct {
	ID         int64                  `json:"id"`
	At         string                 `json:"at"` // UTC
	DocumentID string                 `json:"document_id"`
	Allowed    bool                   `json:"allowed"`
	Reason     membership.Reason      `json:"reason"`
	Detail     string                 `json:"detail,omitempty"`
	Member     *member.Member         `json:"member,omitempty"`
	Membership *membership.Membership `json:"membership,omitempty"`
}

type Gate struct {
	db  *sql.DB
	ts  turnstile.Turnstile
	now func() time.Time

	mu       sync.Mutex // un intento a la vez
	lastDoc  string
	lastTime time.Time

	subsMu sync.Mutex
	subs   map[chan Entry]struct{}
}

func NewGate(db *sql.DB, ts turnstile.Turnstile, now func() time.Time) *Gate {
	return &Gate{db: db, ts: ts, now: now, subs: map[chan Entry]struct{}{}}
}

// Try atiende una cédula digitada. Un intento que llega mientras hay otro se descarta, no se encola.
func (g *Gate) Try(ctx context.Context, typed string) (Entry, error) {
	doc, err := member.Document(typed)
	if err != nil {
		return Entry{}, err
	}
	if !g.mu.TryLock() {
		return Entry{}, ErrBusy
	}
	defer g.mu.Unlock()

	now := g.now()
	if doc == g.lastDoc && now.Sub(g.lastTime) < RepeatWindow {
		return Entry{}, ErrRepeated
	}

	entry, consumes, err := g.decide(ctx, now, doc)
	if err != nil {
		return Entry{}, err
	}
	if entry.Allowed {
		if err := g.ts.Open(); err != nil {
			// No pasó nadie: no se cuenta como ingreso ni se gasta la entrada.
			log.Printf("torniquete %s: %v", g.ts.Name(), err)
			entry.Allowed, entry.Reason, consumes = false, TurnstileFault, false
		} else {
			g.lastDoc, g.lastTime = doc, now
		}
	}
	// Si el cliente se desconecta después de abrir, el ingreso se registra igual.
	if err := g.record(context.WithoutCancel(ctx), now, &entry, consumes); err != nil {
		return Entry{}, fmt.Errorf("registrar el ingreso: %w", err)
	}
	g.publish(entry)
	return entry, nil
}

func (g *Gate) decide(ctx context.Context, now time.Time, doc string) (entry Entry, consumes bool, err error) {
	entry = Entry{At: store.Stamp(now), DocumentID: doc, Reason: NotRegistered}
	m, err := member.ByDocument(ctx, g.db, doc)
	if errors.Is(err, member.ErrNotFound) {
		return entry, false, nil
	}
	if err != nil {
		return entry, false, err
	}
	entry.Member = &m

	all, err := membership.ByMember(ctx, g.db, m.ID)
	if err != nil {
		return entry, false, err
	}
	grace, err := GraceDays(ctx, g.db)
	if err != nil {
		return entry, false, err
	}
	today := date.Of(now)
	from, to := today.Bounds(now.Location())
	var usedToday bool
	err = g.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM access_logs WHERE member_id = ? AND consumed = 1 AND at >= ? AND at < ?)`,
		m.ID, store.Stamp(from), store.Stamp(to)).Scan(&usedToday)
	if err != nil {
		return entry, false, err
	}

	entry.Reason, entry.Membership = membership.Evaluate(all, today, grace, usedToday)
	entry.Allowed = entry.Reason.Allows()
	return entry, entry.Allowed && entry.Membership.SessionsTotal != nil && !usedToday, nil
}

func (g *Gate) record(ctx context.Context, now time.Time, e *Entry, consumes bool) error {
	return store.Tx(ctx, g.db, func(tx *sql.Tx) error {
		if consumes {
			if _, err := tx.ExecContext(ctx, `UPDATE memberships SET sessions_used = sessions_used + 1 WHERE id = ?`, e.Membership.ID); err != nil {
				return err
			}
			e.Membership.SessionsUsed++
		}
		return insert(ctx, tx, e, consumes)
	})
}

func insert(ctx context.Context, tx *sql.Tx, e *Entry, consumed bool) error {
	var memberID *int64
	if e.Member != nil {
		memberID = &e.Member.ID
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO access_logs (document_id, member_id, at, allowed, reason, detail, consumed) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.DocumentID, memberID, e.At, e.Allowed, e.Reason, e.Detail, consumed)
	if err != nil {
		return err
	}
	e.ID, err = res.LastInsertId()
	return err
}

// Open abre desde recepción sin cédula (una visita, un proveedor). Siempre queda quién y por qué.
func (g *Gate) Open(ctx context.Context, userID int64, reason string) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Entry{}, ErrReason
	}
	if !g.mu.TryLock() {
		return Entry{}, ErrBusy
	}
	defer g.mu.Unlock()

	now := g.now()
	entry := Entry{At: store.Stamp(now), Allowed: true, Reason: ManualOpen, Detail: reason}
	// Primero el registro: una apertura sin cédula que no se pueda anotar no se hace.
	err := store.Tx(ctx, g.db, func(tx *sql.Tx) error {
		if err := store.Audit(ctx, tx, now, userID, "apertura_manual", reason); err != nil {
			return err
		}
		return insert(ctx, tx, &entry, false)
	})
	if err != nil {
		return Entry{}, err
	}
	if err := g.ts.Open(); err != nil {
		return Entry{}, fmt.Errorf("el torniquete no respondió: %w", err)
	}
	g.publish(entry)
	return entry, nil
}

// Day devuelve los ingresos de un día, el más reciente primero.
func (g *Gate) Day(ctx context.Context, day date.Date) ([]Entry, error) {
	from, to := day.Bounds(g.now().Location())
	return g.list(ctx, `a.at >= ? AND a.at < ? ORDER BY a.id DESC`, store.Stamp(from), store.Stamp(to))
}

func (g *Gate) ByMember(ctx context.Context, memberID int64, limit int) ([]Entry, error) {
	return g.list(ctx, `a.member_id = ? ORDER BY a.id DESC LIMIT ?`, memberID, limit)
}

func (g *Gate) list(ctx context.Context, where string, args ...any) ([]Entry, error) {
	rows, err := g.db.QueryContext(ctx, `
		SELECT a.id, a.at, a.document_id, a.allowed, a.reason, a.detail, m.id, COALESCE(m.full_name, ''), COALESCE(m.photo_path, '')
		FROM access_logs a LEFT JOIN members m ON m.id = a.member_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		var e Entry
		var memberID *int64
		var name, photo string
		if err := rows.Scan(&e.ID, &e.At, &e.DocumentID, &e.Allowed, &e.Reason, &e.Detail, &memberID, &name, &photo); err != nil {
			return nil, err
		}
		if memberID != nil {
			e.Member = &member.Member{ID: *memberID, DocumentID: e.DocumentID, FullName: name, Photo: photo}
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// Subscribe avisa cada ingreso a las ventanas abiertas. Hay que llamar a cancel al terminar.
func (g *Gate) Subscribe() (entries <-chan Entry, cancel func()) {
	ch := make(chan Entry, 8)
	g.subsMu.Lock()
	g.subs[ch] = struct{}{}
	g.subsMu.Unlock()
	return ch, func() {
		g.subsMu.Lock()
		delete(g.subs, ch)
		g.subsMu.Unlock()
	}
}

func (g *Gate) publish(e Entry) {
	g.subsMu.Lock()
	defer g.subsMu.Unlock()
	for ch := range g.subs {
		select {
		case ch <- e:
		default: // una ventana trabada no puede frenar la puerta
		}
	}
}

// GraceDays son los días que un socio puede entrar después de vencer (R3).
func GraceDays(ctx context.Context, q member.Querier) (int, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'grace_days'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(value)
}

func SetGraceDays(ctx context.Context, tx *sql.Tx, now time.Time, userID int64, days int) error {
	if days < 0 || days > 30 {
		return ErrGrace
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('grace_days', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.Itoa(days)); err != nil {
		return err
	}
	return store.Audit(ctx, tx, now, userID, "dias_de_gracia", strconv.Itoa(days))
}
