package store

// Cada elemento lleva la base de una versión a la siguiente. Una migración ya
// publicada no se edita: se agrega otra al final.
var migrations = []string{
	// 1: el esqueleto original. IF NOT EXISTS porque esas bases no guardaban su versión.
	`
CREATE TABLE IF NOT EXISTS plans (
	id    INTEGER PRIMARY KEY,
	name  TEXT    NOT NULL,
	price INTEGER NOT NULL,
	kind  TEXT    NOT NULL DEFAULT 'mes'
);
CREATE TABLE IF NOT EXISTS members (
	id          INTEGER PRIMARY KEY,
	document_id TEXT NOT NULL UNIQUE,
	full_name   TEXT NOT NULL,
	photo_path  TEXT,
	created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE IF NOT EXISTS memberships (
	id        INTEGER PRIMARY KEY,
	member_id INTEGER NOT NULL REFERENCES members(id),
	plan_id   INTEGER REFERENCES plans(id),
	starts_at TEXT NOT NULL,
	ends_at   TEXT NOT NULL,
	frozen    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_memberships_member ON memberships(member_id);
CREATE TABLE IF NOT EXISTS payments (
	id          INTEGER PRIMARY KEY,
	member_id   INTEGER NOT NULL REFERENCES members(id),
	amount      INTEGER NOT NULL,
	paid_at     TEXT NOT NULL DEFAULT (datetime('now')),
	voided      INTEGER NOT NULL DEFAULT 0,
	void_reason TEXT,
	user_id     INTEGER REFERENCES users(id)
);
CREATE TABLE IF NOT EXISTS access_logs (
	id          INTEGER PRIMARY KEY,
	document_id TEXT NOT NULL,
	member_id   INTEGER,
	at          TEXT NOT NULL DEFAULT (datetime('now')),
	allowed     INTEGER NOT NULL,
	reason      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_access_logs_at ON access_logs(at);
CREATE TABLE IF NOT EXISTS users (
	id       INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	role     TEXT NOT NULL DEFAULT 'recepcion'
);
`,

	// 2: v0.1. Operadores con contraseña, abonos, sesiones, congelación con fecha y auditoría.
	`
ALTER TABLE users ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN active INTEGER NOT NULL DEFAULT 1;

-- quantity: meses, días o número de entradas según kind.
-- valid_days: plazo para gastar las entradas (solo kind = 'sesiones').
ALTER TABLE plans ADD COLUMN quantity INTEGER NOT NULL DEFAULT 1;
ALTER TABLE plans ADD COLUMN valid_days INTEGER NOT NULL DEFAULT 0;
ALTER TABLE plans ADD COLUMN active INTEGER NOT NULL DEFAULT 1;

ALTER TABLE members ADD COLUMN phone TEXT NOT NULL DEFAULT '';
ALTER TABLE members ADD COLUMN notes TEXT NOT NULL DEFAULT '';

-- El nombre y el precio se copian al vender: cambiar un plan no cambia lo ya vendido.
ALTER TABLE memberships ADD COLUMN plan_name TEXT NOT NULL DEFAULT '';
ALTER TABLE memberships ADD COLUMN price INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memberships ADD COLUMN sessions_total INTEGER;
ALTER TABLE memberships ADD COLUMN sessions_used INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memberships ADD COLUMN frozen_on TEXT;
ALTER TABLE memberships ADD COLUMN cancelled_at TEXT;
ALTER TABLE memberships ADD COLUMN cancel_reason TEXT;
ALTER TABLE memberships ADD COLUMN imported_key TEXT; -- fechas originales, si vino de un CSV
ALTER TABLE memberships ADD COLUMN created_at TEXT NOT NULL DEFAULT '';
UPDATE memberships SET frozen_on = date('now', 'localtime') WHERE frozen = 1;
UPDATE memberships SET plan_name = COALESCE((SELECT name FROM plans WHERE plans.id = plan_id), '');
ALTER TABLE memberships DROP COLUMN frozen;

ALTER TABLE payments ADD COLUMN membership_id INTEGER REFERENCES memberships(id);
ALTER TABLE payments ADD COLUMN method TEXT NOT NULL DEFAULT 'efectivo';
ALTER TABLE payments ADD COLUMN voided_at TEXT;
ALTER TABLE payments ADD COLUMN voided_by INTEGER REFERENCES users(id);
UPDATE payments SET voided_at = paid_at WHERE voided = 1;
ALTER TABLE payments DROP COLUMN voided;
CREATE INDEX idx_payments_paid_at ON payments(paid_at);
CREATE INDEX idx_payments_membership ON payments(membership_id);

-- consumed: este ingreso gastó una entrada. detail: motivo de una apertura manual.
ALTER TABLE access_logs ADD COLUMN consumed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE access_logs ADD COLUMN detail TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_access_logs_member ON access_logs(member_id, at);

CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE audit_log (
	id      INTEGER PRIMARY KEY,
	at      TEXT NOT NULL,
	user_id INTEGER NOT NULL REFERENCES users(id),
	action  TEXT NOT NULL,
	detail  TEXT NOT NULL
);
CREATE INDEX idx_audit_log_at ON audit_log(at);
`,
}
