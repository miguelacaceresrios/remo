package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/auth"
	"github.com/miguelacaceresrios/remo/internal/billing"
	"github.com/miguelacaceresrios/remo/internal/httpapi"
	"github.com/miguelacaceresrios/remo/internal/member"
	"github.com/miguelacaceresrios/remo/internal/membership"
	"github.com/miguelacaceresrios/remo/internal/store"
)

var bogota = time.FixedZone("Bogotá", -5*3600)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type turnstile struct {
	opened atomic.Int32
	broken atomic.Bool
}

func (t *turnstile) Open() error {
	if t.broken.Load() {
		return errors.New("sin respuesta")
	}
	t.opened.Add(1)
	return nil
}
func (*turnstile) Name() string { return "prueba" }

type client struct {
	t    *testing.T
	http *http.Client
	url  string
}

type gym struct {
	client // con sesión de administrador
	db     *sql.DB
	clock  *clock
	gate   *turnstile
}

func newGym(t *testing.T) *gym {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "remo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// 21:00 en Bogotá ya es el día siguiente en UTC: un buen momento para que fallen las fechas.
	c := &clock{t: time.Date(2026, 3, 10, 21, 0, 0, 0, bogota)}
	ts := &turnstile{}
	s := &httpapi.Server{
		DB: db, Auth: auth.New(db, c.now, bcrypt.MinCost), Gate: access.NewGate(db, ts, c.now), Now: c.now,
		Photos: filepath.Join(dir, "fotos"), Web: fstest.MapFS{"index.html": {Data: []byte("remo")}},
	}
	server := httptest.NewServer(s.Routes())
	t.Cleanup(server.Close)
	g := &gym{client: newClient(t, server.URL), db: db, clock: c, gate: ts}
	g.want(200, "POST", "/api/setup", `{"username":"Miguel","password":"secreta-123"}`, nil)
	return g
}

// pass deja pasar días y vuelve a entrar: la sesión dura un turno.
func (g *gym) pass(days int) {
	g.t.Helper()
	g.clock.add(time.Duration(days) * 24 * time.Hour)
	g.want(200, "POST", "/api/login", `{"username":"miguel","password":"secreta-123"}`, nil)
}

func newClient(t *testing.T, url string) client {
	jar, _ := cookiejar.New(nil)
	return client{t: t, http: &http.Client{Jar: jar}, url: url}
}

func (c client) do(method, path string, body io.Reader) (int, []byte) {
	req, err := http.NewRequest(method, c.url+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (c client) want(status int, method, path, body string, out any) {
	c.t.Helper()
	got, data := c.do(method, path, strings.NewReader(body))
	if got != status {
		c.t.Fatalf("%s %s = %d, se esperaba %d: %s", method, path, got, status, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v en %s", method, path, err, data)
		}
	}
}

func (g *gym) plan(body string) int64 {
	g.t.Helper()
	var p membership.Plan
	g.want(200, "POST", "/api/plans", body, &p)
	return p.ID
}

func (g *gym) monthly() int64 {
	return g.plan(`{"name":"Mensual","price":80000,"kind":"mes","quantity":1,"active":true}`)
}

func (g *gym) member(doc string) int64 {
	g.t.Helper()
	var m member.Member
	g.want(201, "POST", "/api/members", fmt.Sprintf(`{"document_id":%q,"full_name":"Ana Peña Ruiz"}`, doc), &m)
	return m.ID
}

func (g *gym) sell(memberID, planID, paid int64) membership.Membership {
	g.t.Helper()
	var m membership.Membership
	g.want(201, "POST", "/api/memberships", fmt.Sprintf(`{"member_id":%d,"plan_id":%d,"paid":%d,"method":"efectivo"}`, memberID, planID, paid), &m)
	return m
}

func (g *gym) enter(doc string) access.Entry {
	g.t.Helper()
	g.clock.add(access.RepeatWindow)
	var e access.Entry
	g.want(200, "POST", "/api/access", fmt.Sprintf(`{"document_id":%q}`, doc), &e)
	return e
}

func (g *gym) cash(day string) billing.Day {
	g.t.Helper()
	var d billing.Day
	g.want(200, "GET", "/api/cash?date="+day, "", &d)
	return d
}

func TestMemberEntersWhileUpToDate(t *testing.T) {
	g := newGym(t)
	if e := g.enter("1098765432"); e.Allowed || e.Reason != access.NotRegistered {
		t.Fatalf("desconocido: %+v", e)
	}
	id := g.member("1.098.765.432")
	if e := g.enter("1098765432"); e.Allowed || e.Reason != membership.NoMembership {
		t.Fatalf("sin mensualidad: %+v", e)
	}

	m := g.sell(id, g.monthly(), 80000)
	if m.StartsAt != "2026-03-10" || m.EndsAt != "2026-04-09" {
		t.Fatalf("vigencia %s a %s", m.StartsAt, m.EndsAt)
	}
	if e := g.enter("1098765432"); !e.Allowed || e.Member.FullName != "Ana Peña Ruiz" {
		t.Fatalf("al día: %+v", e)
	}
	g.pass(30) // 9 de abril a las 21:00: último día
	if e := g.enter("1098765432"); !e.Allowed {
		t.Fatalf("el último día entra: %+v", e)
	}
	g.pass(1)
	if e := g.enter("1098765432"); e.Allowed || e.Reason != membership.Expired {
		t.Fatalf("vencida: %+v", e)
	}
	if n := g.gate.opened.Load(); n != 2 {
		t.Fatalf("el torniquete abrió %d veces, se esperaban 2", n)
	}

	g.want(204, "PUT", "/api/settings", `{"grace_days":2}`, nil)
	if e := g.enter("1098765432"); !e.Allowed || e.Reason != membership.InGrace {
		t.Fatalf("con gracia: %+v", e)
	}
}

func TestRepeatedKeypressesOpenOnce(t *testing.T) {
	g := newGym(t)
	g.sell(g.member("10000001"), g.monthly(), 80000)

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if status, _ := g.do("POST", "/api/access", strings.NewReader(`{"document_id":"10000001"}`)); status == 200 {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 1 || g.gate.opened.Load() != 1 {
		t.Fatalf("%d respuestas y %d aperturas, se esperaba 1 y 1", allowed.Load(), g.gate.opened.Load())
	}
}

func TestSessionsAreSpentOncePerDay(t *testing.T) {
	g := newGym(t)
	id := g.member("10000001")
	g.sell(id, g.plan(`{"name":"Tiquetera","price":30000,"kind":"sesiones","quantity":2,"valid_days":30,"active":true}`), 30000)

	g.gate.broken.Store(true)
	if e := g.enter("10000001"); e.Allowed || e.Reason != access.TurnstileFault {
		t.Fatalf("torniquete dañado: %+v", e)
	}
	g.gate.broken.Store(false)

	for i, want := range []struct {
		allowed bool
		used    int
	}{{true, 1}, {true, 1}} { // sale y vuelve el mismo día
		if e := g.enter("10000001"); e.Allowed != want.allowed || e.Membership.SessionsUsed != want.used {
			t.Fatalf("ingreso %d: %+v usada %d", i, e, e.Membership.SessionsUsed)
		}
	}
	g.pass(1)
	g.enter("10000001")
	if e := g.enter("10000001"); !e.Allowed || e.Membership.SessionsUsed != 2 {
		t.Fatalf("vuelve el día de la última: %+v", e)
	}
	g.pass(1)
	if e := g.enter("10000001"); e.Allowed || e.Reason != membership.NoSessions {
		t.Fatalf("sin entradas: %+v", e)
	}
}

func TestFreezingGivesTheDaysBack(t *testing.T) {
	g := newGym(t)
	id, plan := g.member("10000001"), g.monthly()
	first := g.sell(id, plan, 80000)
	second := g.sell(id, plan, 80000)
	if second.StartsAt != "2026-04-10" || second.EndsAt != "2026-05-09" {
		t.Fatalf("pagar antes no quita días: %s a %s", second.StartsAt, second.EndsAt)
	}

	freeze := fmt.Sprintf("/api/memberships/%d/", first.ID)
	g.want(409, "POST", fmt.Sprintf("/api/memberships/%d/freeze", second.ID), "", nil)
	g.want(204, "POST", freeze+"freeze", "", nil)
	g.want(409, "POST", freeze+"freeze", "", nil)
	if e := g.enter("10000001"); e.Allowed || e.Reason != membership.Frozen {
		t.Fatalf("congelada: %+v", e)
	}
	g.pass(40) // más de lo que le quedaba
	if e := g.enter("10000001"); e.Reason != membership.Frozen {
		t.Fatalf("sigue congelada: %+v", e)
	}
	g.want(204, "POST", freeze+"unfreeze", "", nil)

	var detail struct{ Memberships []membership.Membership }
	g.want(200, "GET", fmt.Sprintf("/api/members/%d", id), "", &detail)
	got := detail.Memberships
	if got[1].EndsAt != "2026-05-19" || got[0].StartsAt != "2026-05-20" || got[0].EndsAt != "2026-06-18" {
		t.Fatalf("fechas tras descongelar: %+v", got)
	}
	if e := g.enter("10000001"); !e.Allowed {
		t.Fatalf("vuelve a entrar: %+v", e)
	}
}

func TestPartialPaymentsAndCash(t *testing.T) {
	g := newGym(t)
	id, plan := g.member("10000001"), g.monthly()
	m := g.sell(id, plan, 50000)
	pay := fmt.Sprintf("/api/memberships/%d/payments", m.ID)
	g.want(400, "POST", pay, `{"amount":30001,"method":"efectivo"}`, nil)
	g.want(400, "POST", pay, `{"amount":0,"method":"efectivo"}`, nil)
	g.want(400, "POST", pay, `{"amount":1000,"method":"cheque"}`, nil)
	g.want(204, "POST", pay, `{"amount":30000,"method":"transferencia"}`, nil)
	g.want(400, "POST", pay, `{"amount":1,"method":"efectivo"}`, nil)

	day := g.cash("2026-03-10")
	if day.Total != 80000 || day.ByMethod["efectivo"] != 50000 || day.ByMethod["transferencia"] != 30000 {
		t.Fatalf("caja: %+v", day)
	}

	// Anular al día siguiente no toca la caja que ya se cerró.
	g.pass(1)
	void := fmt.Sprintf("/api/payments/%d/void", day.Received[1].ID)
	g.want(400, "POST", void, `{"reason":"  "}`, nil)
	g.want(204, "POST", void, `{"reason":"la transferencia no llegó"}`, nil)
	g.want(409, "POST", void, `{"reason":"otra vez"}`, nil)
	if old := g.cash("2026-03-10"); old.Total != 80000 {
		t.Fatalf("la caja de ayer cambió: %d", old.Total)
	}
	if today := g.cash("2026-03-11"); today.Total != -30000 || len(today.Voided) != 1 || today.Voided[0].VoidedBy != "miguel" {
		t.Fatalf("caja de hoy: %+v", today)
	}
	g.want(204, "POST", pay, `{"amount":30000,"method":"efectivo"}`, nil) // vuelve a deberlo
}

func TestCancellingVoidsThePayments(t *testing.T) {
	g := newGym(t)
	id, plan := g.member("10000001"), g.monthly()
	first, second := g.sell(id, plan, 80000), g.sell(id, plan, 80000)
	path := "/api/memberships/%d/cancel"
	g.want(409, "POST", fmt.Sprintf(path, first.ID), `{"reason":"error"}`, nil)
	g.want(204, "POST", fmt.Sprintf(path, second.ID), `{"reason":"se cobró dos veces"}`, nil)
	g.want(409, "POST", fmt.Sprintf(path, second.ID), `{"reason":"error"}`, nil)
	if day := g.cash("2026-03-10"); day.Total != 80000 || len(day.Voided) != 1 {
		t.Fatalf("caja: %+v", day)
	}
	if next := g.sell(id, plan, 0); next.StartsAt != second.StartsAt {
		t.Fatalf("la nueva empieza el %s", next.StartsAt)
	}
}

func TestChangingAPlanKeepsWhatWasSold(t *testing.T) {
	g := newGym(t)
	id, plan := g.member("10000001"), g.monthly()
	g.sell(id, plan, 0)
	g.want(200, "PUT", fmt.Sprintf("/api/plans/%d", plan), `{"name":"Mensual 2027","price":95000,"kind":"mes","quantity":1,"active":false}`, nil)
	g.want(404, "POST", "/api/memberships", fmt.Sprintf(`{"member_id":%d,"plan_id":%d,"paid":0,"method":""}`, id, plan), nil)
	g.want(400, "POST", "/api/plans", `{"name":"Mala","price":1,"kind":"sesiones","quantity":5,"active":true}`, nil)

	var detail struct{ Memberships []membership.Membership }
	g.want(200, "GET", fmt.Sprintf("/api/members/%d", id), "", &detail)
	if m := detail.Memberships[0]; m.PlanName != "Mensual" || m.Price != 80000 {
		t.Fatalf("lo vendido cambió: %+v", m)
	}
}

func TestMembersAreFoundWithoutAccents(t *testing.T) {
	g := newGym(t)
	g.member("10000001")
	g.want(409, "POST", "/api/members", `{"document_id":"10.000.001","full_name":"Otra"}`, nil)
	g.want(400, "POST", "/api/members", `{"document_id":"12a4","full_name":"Otra"}`, nil)
	g.want(400, "POST", "/api/members", `{"document_id":"12345","full_name":"  "}`, nil)
	for q, want := range map[string]int{"": 1, "pena+ana": 1, "RUIZ": 1, "10.000": 1, "0000": 0, "juan": 0, "%25": 0} {
		var list []member.Member
		g.want(200, "GET", "/api/members?q="+q, "", &list)
		if len(list) != want {
			t.Errorf("buscar %q encontró %d, se esperaba %d", q, len(list), want)
		}
	}
}

func TestManualOpeningNeedsAReason(t *testing.T) {
	g := newGym(t)
	g.want(400, "POST", "/api/access/open", `{"reason":""}`, nil)
	g.want(200, "POST", "/api/access/open", `{"reason":"entra el técnico"}`, nil)
	var entries []access.Entry
	g.want(200, "GET", "/api/access?date=2026-03-10", "", &entries)
	if len(entries) != 1 || entries[0].Detail != "entra el técnico" || g.gate.opened.Load() != 1 {
		t.Fatalf("registro: %+v", entries)
	}
	var user string
	err := g.db.QueryRow(`SELECT u.username FROM audit_log a JOIN users u ON u.id = a.user_id WHERE a.action = 'apertura_manual'`).Scan(&user)
	if err != nil || user != "miguel" {
		t.Fatalf("auditoría: %q %v", user, err)
	}
}

func TestReceptionCannotDoAdminWork(t *testing.T) {
	g := newGym(t)
	g.want(204, "POST", "/api/users", `{"username":"laura","password":"recepcion-1","role":"recepcion"}`, nil)
	desk := newClient(t, g.url)
	desk.want(401, "GET", "/api/members", "", nil)
	desk.want(200, "POST", "/api/login", `{"username":" Laura ","password":"recepcion-1"}`, nil)
	desk.want(200, "GET", "/api/members", "", nil)
	desk.want(409, "POST", "/api/setup", `{"username":"intruso","password":"intruso-123"}`, nil)
	for _, call := range [][2]string{
		{"POST", "/api/plans"}, {"PUT", "/api/plans/1"}, {"POST", "/api/memberships/1/cancel"}, {"POST", "/api/payments/1/void"},
		{"GET", "/api/settings"}, {"PUT", "/api/settings"}, {"GET", "/api/users"}, {"POST", "/api/users"}, {"PUT", "/api/users/1"},
	} {
		desk.want(403, call[0], call[1], `{}`, nil)
	}

	g.want(204, "PUT", "/api/users/2", `{"role":"recepcion","active":false}`, nil)
	desk.want(401, "GET", "/api/members", "", nil)
	g.want(409, "PUT", "/api/users/1", `{"role":"recepcion","active":true}`, nil) // el último administrador
}

func TestLoginIsThrottled(t *testing.T) {
	g := newGym(t)
	other := newClient(t, g.url)
	for range 5 {
		other.want(401, "POST", "/api/login", `{"username":"miguel","password":"adivinando"}`, nil)
	}
	other.want(429, "POST", "/api/login", `{"username":"miguel","password":"secreta-123"}`, nil)
	g.clock.add(time.Minute)
	other.want(200, "POST", "/api/login", `{"username":"miguel","password":"secreta-123"}`, nil)
	g.clock.add(auth.SessionLifetime + time.Second)
	other.want(401, "GET", "/api/members", "", nil)
}

func TestOtherWebsitesAreRejected(t *testing.T) {
	g := newGym(t)
	send := func(change func(*http.Request)) int {
		req, _ := http.NewRequest("POST", g.url+"/api/access/open", strings.NewReader(`{"reason":"x"}`))
		change(req)
		resp, err := g.http.Do(req) // con la sesión puesta
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := send(func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); got != 403 {
		t.Errorf("otro sitio: %d", got)
	}
	if got := send(func(r *http.Request) { r.Header.Set("Origin", "https://malo.example") }); got != 403 {
		t.Errorf("otro origen: %d", got)
	}
	if got := send(func(r *http.Request) { r.Host = "malo.example" }); got != 403 {
		t.Errorf("otro Host: %d", got)
	}
	if g.gate.opened.Load() != 0 {
		t.Error("el torniquete abrió")
	}
}

func TestPhotoIsCheckedByContent(t *testing.T) {
	g := newGym(t)
	path := fmt.Sprintf("/api/members/%d/photo", g.member("10000001"))
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	var saved struct{ Photo string }
	status, data := g.do("PUT", path, bytes.NewReader(png))
	if status != 200 || json.Unmarshal(data, &saved) != nil {
		t.Fatalf("foto: %d %s", status, data)
	}
	if status, got := g.do("GET", "/photos/"+saved.Photo, nil); status != 200 || !bytes.Equal(got, png) {
		t.Fatalf("leer la foto: %d", status)
	}
	g.want(400, "PUT", path, "<html><script>alert(1)</script>", nil)
	g.want(404, "GET", "/photos/..%2Fremo.db", "", nil)
	newClient(t, g.url).want(401, "GET", "/photos/"+saved.Photo, "", nil)
}

func TestReceptionSeesEntriesLive(t *testing.T) {
	g := newGym(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", g.url+"/api/access/stream", nil)
	resp, err := g.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	g.enter("99999999")
	buf := make([]byte, 512)
	n, err := resp.Body.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "no_registrado") {
		t.Fatalf("aviso: %q %v", buf[:n], err)
	}
}
