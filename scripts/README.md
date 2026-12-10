# scripts/

Scripts de migración Coloso → Remo.

- `migrate_coloso.*` — migración **idempotente** (re-ejecutable sin duplicar).
  Pendiente de escribir una vez se confirme el motor de BD de Coloso.

Regla: los scripts leen de `data/sample_anon.*` en desarrollo.
Nunca commitear dumps ni data real (ver `.gitignore`).
