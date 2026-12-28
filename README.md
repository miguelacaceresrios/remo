![Remo: mensualidades y torniquete para gimnasios](/banner.png)


Sistema de escritorio para gimnasios. Lleva los socios y sus mensualidades, y abre el torniquete con la cédula. Todo corre en el PC del gimnasio, sin depender de internet.

[![CI](https://github.com/miguelacaceresrios/remo/actions/workflows/ci.yml/badge.svg)](https://github.com/miguelacaceresrios/remo/actions/workflows/ci.yml)

> **Estado:** v0.1. Funciona completo con torniquete simulado. Falta el ESP32 (v0.2), así que todavía no reemplaza al sistema del gimnasio.

![Recepción: la socia pasa](docs/recepcion.webp)

## Qué hace

- **Ingreso:** el socio digita su cédula y pasa si está al día. Recepción ve su foto, si debe, y el motivo si no pasa.
- **Mensualidades:** planes por meses, días o entradas; abonos y congelaciones. Pagar antes no quita días.
- **Caja:** los pagos no se borran; se anulan con motivo y usuario. Anular hoy no cambia la caja de ayer.
- **Historial:** quién entró, a quién se le negó el paso y por qué. También quién abrió sin cédula.
- **Usuarios:** recepción atiende; el administrador además maneja planes, anulaciones y usuarios.
- **Copias:** una por día, automática; conserva las últimas 30.
- **Importación:** trae los socios de otro sistema desde un CSV.

## Usarlo

Necesitas [Go](https://go.dev/dl/) 1.26 o más nuevo.

```bash
go build -o remo.exe ./cmd/remo
./remo.exe -datos C:\Remo
```

Se abre en el navegador, en `http://127.0.0.1:8787`. La primera vez pide crear el administrador. En la carpeta de datos quedan la base (`remo.db`), las `fotos` y las `copias`.

Las copias están en el mismo disco: lleva esa carpeta también a una USB o a otro equipo. No incluyen las fotos.

### Traer los socios

El CSV necesita columnas de cédula, nombre y vencimiento; también acepta inicio, plan y teléfono. Entiende el que guarda Excel en español (punto y coma, tildes ANSI, fechas día/mes/año). Primero un ensayo, que no guarda nada:

```bash
./remo.exe -datos C:\Remo importar -ensayo socios.csv
./remo.exe -datos C:\Remo importar socios.csv
```

Se puede repetir sin duplicar. Las filas con problemas se saltan y se informan por número de línea. Hay un archivo de ejemplo con datos falsos en [`data/sample_anon.csv`](data/sample_anon.csv).

## Cómo funciona el ingreso

```
teclado → ESP32 → Remo → relé → torniquete
```

1. El socio digita la cédula en el teclado conectado al ESP32.
2. Remo revisa la mensualidad y responde.
3. Si puede pasar, el ESP32 abre el torniquete una sola vez.
4. El ingreso se registra cuando el torniquete gira.

Esto es el diseño para v0.2. En v0.1 la cédula se digita en la pantalla de recepción y el torniquete es simulado.

Se atiende un intento a la vez, sin cola y sin reintentos de apertura. Las solicitudes repetidas se descartan, y el propio ESP32 se niega a abrir dos veces por el mismo intento.

## Stack

| Parte | Tecnología |
|---|---|
| Servicio y lógica | Go |
| Base de datos | SQLite |
| Ventana | HTML, CSS y JavaScript sin dependencias, dentro del ejecutable |
| Torniquete | ESP32 y relé |
| Sistema | Windows |

## Estructura

```
remo/
├── cmd/remo/          arranque, copias diarias e importación
├── internal/
│   ├── access/        decide, abre una vez y registra
│   ├── auth/          usuarios, sesiones y permisos
│   ├── billing/       pagos y caja
│   ├── date/          días de calendario
│   ├── httpapi/       API para la ventana
│   ├── importer/      CSV de otros sistemas
│   ├── member/        socios
│   ├── membership/    planes y vigencias
│   ├── store/         SQLite, migraciones y copias
│   └── turnstile/     torniquete simulado
├── web/               la ventana
├── firmware/esp32/    teclado y relé (borrador)
└── docs/
```

Las reglas y las decisiones están en [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Pruebas

```bash
go test ./...
```

## Ruta

- [x] **v0.1** Socios, planes, pagos y torniquete simulado
- [ ] **v0.2** ESP32 y torniquete real
- [ ] **v0.3** Reportes. *(La caja, las copias y la importación ya están.)*
- [ ] **v1.0** Instalador y manual

## El nombre

*Regalecus glesne* es el pez remo.

## Licencias de terceros

La tipografía [Anton](https://fonts.google.com/specimen/Anton) tiene licencia SIL Open Font ([texto](web/anton-LICENSE.txt)).
