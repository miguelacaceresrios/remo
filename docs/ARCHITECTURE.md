# Arquitectura de Remo

## Piezas

- **Servicio Go** (`cmd/remo`): proceso local en el PC del gimnasio. Expone una
  API HTTP en `127.0.0.1:8787` con la que hablan la ventana y el ESP32.
- **SQLite** (`internal/store`): toda la data (socios, planes, pagos, logs).
- **Ventana Wails** (`web/`): la interfaz de recepción. Pendiente.
- **ESP32** (`firmware/esp32`): teclado + relé del torniquete.

## Flujo de ingreso

```
teclado → ESP32 → POST /access → Remo decide → (si pasa) relé → torniquete
                                      │
                                      └─ registra el intento en access_logs
```

- Se atiende **un intento a la vez** (`httpapi` serializa con un lock y descarta
  solapamientos con `429`, sin cola).
- **Una sola apertura por intento**: el servicio pide abrir una vez; el ESP32,
  además, no abre dos veces por el mismo intento.

## Paquetes `internal/`

| Paquete | Rol |
|---|---|
| `store` | abre SQLite y crea el esquema (idempotente) |
| `member` | socios (cédula = identificador de ingreso) |
| `membership` | planes y vigencias; regla de "vigente a la fecha" |
| `billing` | pagos; no se borran, se anulan con motivo |
| `access` | decide quién entra y registra el intento |
| `turnstile` | torniquete: `Simulated` (v0.1) y `ESP32` (v0.2) |
| `auth` | operadores y auditoría |
| `httpapi` | API HTTP para la ventana y el ESP32 |

## Reglas de negocio (de `LEGACY_CONTEXT.md`)

- **R1** acceso si la membresía está vigente a la fecha → `access.evaluate`.
- **R2** identificador de ingreso = cédula → `members.document_id`.
- **R3** días de gracia tras el vencimiento → `access.Decider.GraceDays`.
- **R4** congelación de plan → `memberships.frozen`.
- **R5** pagos no se borran, se anulan → `payments.voided` + motivo.
- **R6** planes por días / sesiones / mes → `plans.kind`.

## Cómo correr (en casa)

```bash
go mod tidy      # descarga modernc.org/sqlite y genera go.sum
go run ./cmd/remo
# en otra terminal:
curl -X POST http://127.0.0.1:8787/access -d "{\"document_id\":\"10000001\"}"
```
