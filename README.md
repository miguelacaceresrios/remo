# Remo

Sistema de gestión para gimnasio: afiliados, membresías, pagos y control de acceso.
Reemplaza al sistema heredado **Coloso**.

## Estado

En desarrollo. Migración de datos desde Coloso en curso.

## Estructura

```
remo/
├── data/
│   └── sample_anon.csv      # datos FALSOS para desarrollo (los reales nunca se versionan)
├── scripts/
│   └── migrate_coloso.*     # migración idempotente Coloso -> Remo
├── LEGACY_CONTEXT.md        # estructura y reglas del sistema heredado (sin datos reales)
└── README.md
```

## Reglas de datos

- Los datos reales (cédulas de clientes) **no entran al repositorio**. Ver `.gitignore`.
- El desarrollo se hace contra `data/sample_anon.*` (datos falsos).
- Tratamiento de datos personales conforme a la Ley 1581 de 2012 (Colombia).

## Desarrollo

Pendiente: stack, instalación y comandos.
