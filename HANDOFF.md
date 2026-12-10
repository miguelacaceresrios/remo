# HANDOFF — estado de trabajo Remo

> Nota de continuidad para retomar en casa sin ir y venir al gym.
> Última actualización: 2026-12-10

---

## Contexto de la máquina (PC del gym)

| Campo | Valor |
|---|---|
| Hostname | `ADAX-SARAVENA` |
| Usuario | `GYM` |
| SO | Windows 10 Pro 10.0.19045 (64-bit AMD64) |
| Ruta de trabajo | `C:\Users\GYM\Desktop\remo` |
| Git | Instalado vía winget — `C:\Program Files\Git\cmd\git.exe` (v2.56.1) |
| Motores de BD como servicio | **NINGUNO detectado** (ni SQL Server, MySQL, Firebird, Postgres) |

### Coloso — IDENTIFICADO ✅
| Campo | Valor |
|---|---|
| Instalación | `D:\Coloso\` (disco **D:**, no C:) |
| Ejecutable | `D:\Coloso\Colosoold.exe` (y `Coloso.exe`) — app **VB6** (`.ocx`: MSCHRT20, RelMM) |
| Motor BD | **Microsoft Access / JET 3.5** (`MSJET35.DLL`, `VBAJET32.DLL`) |
| **BD viva** | **`D:\Coloso\COLOSO.ugo`** (12,76 MB) = un `.mdb` de Access con extensión cambiada |
| Lock | `COLOSO.ldb` presente ⇒ la app estaba abierta al copiar |
| Plantilla original | `D:\Coloso\Paquete\colosoOri.mdb` (vacía, 2007) |
| Config torniquete | Sin `.ini/.config` → probablemente dentro de la BD o embebida en el `.exe` |

### Backup realizado
- Carpeta: `D:\coloso_backup\coloso_2026-12-10_1102\` (LOCAL, gitignoreado, **nunca al repo**)
- `COLOSO.ugo` verificado byte-a-byte. `SHA256: 524621F122F9C53EBF56867EBFEF6CFBDF295681E87FA22033C089B5656C5B29`
- Sistema completo: 1.455 archivos, 253,9 MB.

👉 Siguiente paso en casa: abrir `COLOSO.ugo` como Access (copiar a `.mdb` y abrir con driver ACE/JET)
para leer el schema real y rellenar la sección 3 de `LEGACY_CONTEXT.md`.
Para copia 100% consistente: cerrar Coloso y re-copiar en frío.

---

## Hecho ✅

- [x] Estructura del repo creada (sin ninguna mención de Claude).
- [x] `.gitignore` que bloquea dumps/BD/data real y permite solo `data/sample_anon*`.
- [x] `README.md` del proyecto.
- [x] `LEGACY_CONTEXT.md` (estructura y reglas de Coloso).
- [x] `data/sample_anon.csv` (datos FALSOS para desarrollo).
- [x] `scripts/README.md` (placeholder migración).
- [x] Git instalado y configurado (local al repo): Miguel Ángel Cáceres / miguelacaceresrios@gmail.com
- [x] Commit inicial creado.

## Pendiente ⏳

- [ ] **Push a GitHub** → `https://github.com/miguelacaceresrios/remo.git` (necesita Personal Access Token).
- [ ] En el gym: localizar BD de Coloso, confirmar motor/versión/ruta.
- [ ] Rellenar schema real en `LEGACY_CONTEXT.md` (tablas, columnas, conteos).
- [ ] Decidir stack de Remo (pendiente definir).
- [ ] Escribir `scripts/migrate_coloso.*` idempotente.

---

## Cómo retomar y hacer el PUSH (en casa)

```powershell
cd C:\Users\GYM\Desktop\remo   # (o la ruta donde lo copies)
git status
git log --oneline

# Push (pedirá usuario + Personal Access Token como contraseña):
git push -u origin main
```

Crear el token en: GitHub → Settings → Developer settings → Personal access tokens → Fine-grained → repo `remo` con permiso Contents: Read/Write.

---

## Stack real del proyecto (definido en el README remoto)

| Parte | Tecnología |
|---|---|
| Servicio y lógica | **Go** |
| Base de datos | **SQLite** |
| Ventana de escritorio | **Wails** (HTML + CSS) |
| Torniquete | **ESP32 + relé** |
| Sistema | Windows |

Estructura prevista (del README): `cmd/remo/`, `internal/{member,membership,billing,access,turnstile,auth,store,httpapi}/`, `web/`, `firmware/esp32/`, `docs/`.
Flujo de ingreso: `teclado → ESP32 → Remo → relé → torniquete`.

> OJO: la carpeta `scripts/` y `data/` que creamos son auxiliares para la migración;
> no están en la estructura oficial del README. Reubicar la migración en `docs/` o
> `internal/store/` cuando se decida.

## El repo remoto YA existía

GitHub `remo` tenía historial propio (README real + `banner.png`, 5 commits).
Se hizo **merge** (`--allow-unrelated-histories`, README remoto gana) en vez de forzar,
para no borrar nada. Commit de merge local listo; falta el push.

## Decisiones tomadas

- Data real **nunca** al repo (Ley 1581 de 2012). Desarrollo contra `sample_anon`.
- Commits a nombre de Miguel, sin co-autoría ni firmas de herramientas.
- Git instalado de forma permanente en el PC del gym (se seguirá trabajando aquí).
- README oficial = el que ya estaba en GitHub (stack Go/SQLite/Wails/ESP32).
