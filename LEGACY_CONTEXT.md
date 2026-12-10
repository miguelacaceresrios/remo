# LEGACY_CONTEXT — Migración Coloso → Remo

> Contexto del sistema heredado (Coloso) que Remo reemplaza.
> Este archivo documenta **estructura y reglas**, nunca datos reales.
> La data real vive fuera del repo (USB cifrada) y está en `.gitignore`.

---

## 0. Estado

| Campo | Valor |
|---|---|
| Fecha de extracción | `YYYY-MM-DD` |
| Extraído por | Miguel Ángel Cáceres |
| Equipo origen | Server del gimnasio (`HOSTNAME`, Windows `VERSION`) |
| Medio | USB cifrada (`BitLocker` / `7z AES-256`) |
| Autorizado por | `NOMBRE (dueño/admin del gimnasio)` |
| Hash del dump | `SHA-256: ...` |

---

## 1. Sistema origen

| Campo | Valor |
|---|---|
| Nombre comercial | Coloso / Collosus (`confirmar`) |
| Versión | `...` |
| Ruta de instalación | `C:\...` |
| Tipo | App de escritorio Windows (`.NET / Delphi / VB6 / otro`) |
| Motor de BD | `SQL Server Express / MySQL / Firebird / Access / SQLite` |
| Versión del motor | `...` |
| Instancia / archivo | `.\SQLEXPRESS` / `C:\...\coloso.fdb` |
| Nombre de la BD | `...` |
| Connection string | `ubicación del .config; NO pegar credenciales` |
| Años en operación | `~N` |
| Usuarios registrados | ~1000 (`conteo exacto: ...`) |

---

## 2. Extracción (comandos usados)

```powershell
# Reconocimiento
Get-Service | Where-Object { $_.Name -match 'SQL|MySQL|Maria|Firebird|Postgre' }
Get-ChildItem C:\ -Recurse -ErrorAction SilentlyContinue `
  -Include *.mdf,*.fdb,*.gdb,*.mdb,*.accdb,*.db,*.sqlite,*.bak
```

```powershell
# SQL Server (usar el que aplique)
sqlcmd -S .\SQLEXPRESS -E -Q "BACKUP DATABASE [NOMBRE] TO DISK='C:\tmp\coloso.bak' WITH COPY_ONLY"
# MySQL
mysqldump --single-transaction --routines -u root -p NOMBRE > coloso.sql
```

```powershell
# Integridad del dump
Get-FileHash .\coloso.bak -Algorithm SHA256
```

---

## 3. Schema heredado

> Completar una fila por tabla. Conteos con `SELECT COUNT(*)`.

| Tabla | Filas | PK | Propósito |
|---|---|---|---|
| `clientes` | | | Datos del afiliado |
| `planes` | | | Catálogo de mensualidades |
| `membresias` | | | Plan asignado + vigencia |
| `pagos` | | | Abonos / recibos |
| `ingresos` | | | Log de torniquete |
| `usuarios` | | | Operadores del sistema |

### 3.1 Detalle por tabla

#### `clientes`
| Columna | Tipo | Null | Notas |
|---|---|---|---|
| | | | |

_(repetir por tabla)_

### 3.2 Relaciones
```
clientes 1──N membresias N──1 planes
clientes 1──N pagos
clientes 1──N ingresos
```
`Confirmar FKs reales — muchos sistemas viejos no las declaran.`

---

## 4. Reglas de negocio observadas

| # | Regla | Evidencia (tabla/columna/pantalla) | Confirmada |
|---|---|---|---|
| R1 | Acceso permitido si la membresía está vigente a la fecha | | ☐ |
| R2 | Identificador de ingreso = cédula | | ☐ |
| R3 | Días de gracia tras vencimiento: `N` | | ☐ |
| R4 | Congelación de plan (pausa) | | ☐ |
| R5 | Pagos parciales / abonos | | ☐ |
| R6 | Planes por días / sesiones / mes | | ☐ |

---

## 5. Integración torniquete

| Campo | Valor |
|---|---|
| Marca / modelo | `...` |
| Conexión | `COM? / TCP IP:PUERTO / USB / relé` |
| Protocolo | `propietario / SDK / señal seca` |
| Lector | `teclado numérico / huella / QR / RFID` |
| Flujo | Cédula → validación → pulso de apertura (`ms`) |
| Ubicación de config | `C:\...\*.ini` |

---

## 6. Calidad de datos (hallazgos)

| Problema | Consulta de detección | Casos | Decisión |
|---|---|---|---|
| Cédulas duplicadas | `SELECT cedula, COUNT(*) FROM clientes GROUP BY cedula HAVING COUNT(*)>1` | | |
| Cédulas con formato inválido | `WHERE cedula NOT LIKE '%[0-9]%'` | | |
| Fechas nulas / imposibles | | | |
| Clientes sin membresía | | | |
| Pagos huérfanos | | | |
| Encoding (ñ, tildes) | | | |

---

## 7. Mapeo Coloso → Remo

| Origen (tabla.columna) | Destino Remo | Transformación |
|---|---|---|
| `clientes.cedula` | `members.document_id` | trim, solo dígitos, unique |
| `clientes.nombre` | `members.full_name` | normalizar mayúsculas |
| `membresias.fecha_fin` | `memberships.ends_at` | a UTC-05 → timestamp |
| `planes.valor` | `plans.price` | entero COP |
| `ingresos.fecha` | `access_logs.at` | |

---

## 8. Plan de migración

1. Restaurar dump en entorno local aislado (nunca en prod).
2. Script idempotente `scripts/migrate_coloso.*` (re-ejecutable sin duplicar).
3. Validación: conteos origen = destino; muestreo de 20 clientes contra la app vieja.
4. Corte: congelar Coloso → migración final → Remo en producción.
5. Coloso en solo-lectura `N` semanas como respaldo.

---

## 9. Seguridad y datos personales

- Data con cédulas de ~1000 personas (Ley 1581 de 2012, Colombia).
- Prohibido en el repo: dumps, `.bak`, `.sql` reales, `.csv` con datos reales, connection strings.
- Para desarrollo usar `data/sample_anon.*` (datos falsos).

`.gitignore` mínimo:
```gitignore
*.bak
*.mdf
*.ldf
*.fdb
*.mdb
*.accdb
/legacy_dump/
.env
```
