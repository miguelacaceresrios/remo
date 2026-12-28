# Arquitectura de Remo

Un solo ejecutable en el PC del gimnasio: sirve la ventana, decide los ingresos y guarda todo en SQLite. No necesita internet.

```
navegador ──HTTP──▶ httpapi ─▶ access ─▶ membership (reglas) ─▶ SQLite
 (este equipo)                   └─▶ turnstile
```

## Reglas

Las marcadas con (?) son supuestos; hay que confirmarlas con el gimnasio.

| # | Regla | Dónde |
|---|---|---|
| R1 | Pasa si hoy está entre el inicio y el vencimiento, ambos incluidos | `membership.Evaluate` |
| R2 | Se identifica con la cédula; puntos y espacios no importan | `member.Document` |
| R3 | Días de gracia configurables, 0 por defecto | `access.GraceDays` |
| R4 | Congelada no pasa. Al descongelar se devuelven los días y se corren las que ya pagó | `membership.Unfreeze` |
| R5 | Se puede abonar. Deber no impide entrar; recepción ve la deuda (?) | `membership.Pay` |
| R6 | Planes por meses, días o entradas. Volver el mismo día no gasta otra entrada (?) | `access.Gate` |
| R7 | Pagar antes no quita días: la nueva empieza al día siguiente del vencimiento | `membership.NextStart` |
| R8 | Un mes desde el 5 llega hasta el 4, y el siguiente empieza el 5 (?) | `date.MonthsEnd` |
| R9 | La misma cédula en menos de 5 segundos es la misma persona oprimiendo dos veces | `access.Gate` |

## Decisiones

**Fechas sin hora.** Las vigencias son días de calendario en texto. Los instantes (pagos, ingresos) se guardan en UTC y se agrupan por día en la hora del equipo.

**Una conexión y un intento a la vez.** Sobra para un gimnasio y evita choques. Un intento que llega mientras hay otro se descarta, no se encola: nadie quiere un torniquete que abre solo después.

**El orden al ingresar es decidir, abrir y registrar.** Si el torniquete falla, no se gasta la entrada y queda como falla. La apertura sin cédula va al revés: si no se puede anotar quién y por qué, no abre.

**La caja es un libro.** Anular suma una salida en el día de la anulación. Una caja que ya se cerró no cambia.

**Lo vendido se copia.** Cada mensualidad guarda el nombre y el precio con que se vendió; cambiar un plan no la toca.

**Lo importado no entra a la caja.** Las mensualidades traídas de otro sistema llegan con precio cero: esa plata se recibió antes de Remo.

**Navegador en vez de Wails, por ahora.** La ventana va dentro del ejecutable y se prueba igual en cualquier equipo. Wails puede envolverla después sin cambiarla.

## Seguridad

Solo escucha en `127.0.0.1`, pero cualquier página abierta en ese navegador podría intentar llamarlo. Por eso cada petición exige sesión (cookie `SameSite=Strict`), se rechazan otros orígenes y se revisa el `Host`. Las contraseñas van con bcrypt; tras cinco fallos hay que esperar un minuto.

La base, las fotos y las copias **no están cifradas**: tienen datos personales (Ley 1581 de 2012), así que el equipo debe tener clave y, si se puede, BitLocker.

## Pendiente para v0.2

- El ESP32 no puede hablar con `127.0.0.1`. Necesita una puerta aparte en la red local que **solo** reciba cédulas, con su propia clave, nunca la API completa.
- El ingreso debe registrarse cuando el torniquete gire, no cuando se da la orden.
- `firmware/esp32` es un borrador sin probar en hardware y no funciona con esta versión.
