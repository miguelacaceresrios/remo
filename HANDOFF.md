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

### Pista importante sobre Coloso
No hay servicio de BD corriendo en esta máquina. Coloso probablemente:
- usa una **BD de archivo** (Access `.mdb/.accdb`, Firebird `.fdb`, SQLite `.db`), o
- la data está en **otro equipo** de la red.

👉 Pendiente en el gym: localizar el archivo de BD y confirmar motor/versión.
```powershell
Get-ChildItem C:\ -Recurse -ErrorAction SilentlyContinue -Include *.mdf,*.fdb,*.gdb,*.mdb,*.accdb,*.db,*.sqlite,*.bak
```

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
