![Remo: mensualidades y torniquete para gimnasios](/banner.png)

# Remo

Sistema de escritorio para gimnasios. Lleva los socios y sus mensualidades, y abre el torniquete con la cédula. Todo corre en el PC del gimnasio, sin depender de internet.

> **Estado:** en diseño. Todavía no hay una versión para instalar.

## Qué hace

- **Ingreso:** el socio digita su cédula y pasa si está al día. Recepción ve su foto y, si no pasa, el motivo.
- **Mensualidades:** planes, renovaciones y congelaciones. Pagar antes no quita días.
- **Caja:** los pagos no se borran; se anulan con motivo y usuario.
- **Historial:** quién entró, a quién se le negó el paso y por qué.

## Cómo funciona el ingreso

```
teclado → ESP32 → Remo → relé → torniquete
```

1. El socio digita la cédula en el teclado conectado al ESP32.
2. Remo revisa la mensualidad y responde.
3. Si puede pasar, el ESP32 abre el torniquete una sola vez.
4. El ingreso se registra cuando el torniquete gira.

Se atiende un intento a la vez, sin cola y sin reintentos de apertura. Las solicitudes repetidas se descartan, y el propio ESP32 se niega a abrir dos veces por el mismo intento.

## Stack

| Parte | Tecnología |
|---|---|
| Servicio y lógica | Go |
| Base de datos | SQLite |
| Ventana de escritorio | Wails, HTML y CSS |
| Torniquete | ESP32 y relé |
| Sistema | Windows |

## Estructura prevista

```
remo/
├── cmd/remo/          arranque y servicio de Windows
├── internal/
│   ├── member/        socios
│   ├── membership/    planes y vigencias
│   ├── billing/       pagos y caja
│   ├── access/        decide quién entra
│   ├── turnstile/     torniquete simulado y ESP32
│   ├── auth/          usuarios y auditoría
│   ├── store/         SQLite y copias de seguridad
│   └── httpapi/       comunicación con la ventana
├── web/               interfaz
├── firmware/esp32/    teclado y relé
└── docs/
```

## Ruta

- [ ] **v0.1** Socios, planes, pagos y torniquete simulado
- [ ] **v0.2** ESP32 y torniquete real
- [ ] **v0.3** Caja, reportes, copias de seguridad e importación desde Excel o CSV
- [ ] **v1.0** Instalador y manual

## El nombre

*Regalecus glesne* es el pez remo.
