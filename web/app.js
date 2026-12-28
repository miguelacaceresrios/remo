// Ventana de Remo. Sin dependencias ni compilación: lo que se ve aquí es lo que corre.

// --- Utilidades ---

// h crea elementos. El texto siempre entra como texto, nunca como HTML.
function h(tag, props = {}, ...children) {
  const el = document.createElement(tag)
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value)
    else if (key in el && key !== 'list') el[key] = value
    else if (value !== undefined && value !== false) el.setAttribute(key, value === true ? '' : value)
  }
  el.append(...children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== false))
  return el
}

const $ = (selector, root = document) => root.querySelector(selector)

class ApiError extends Error {
  constructor(status, message) {
    super(message)
    this.status = status
  }
}

async function api(method, path, body) {
  const isFile = body instanceof Blob
  let response
  try {
    response = await fetch(path, {
      method,
      headers: body && !isFile ? { 'Content-Type': 'application/json' } : {},
      body: isFile ? body : body && JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Remo no responde. Revisa que el programa esté abierto.')
  }
  const data = response.status === 204 ? null : await response.json().catch(() => null)
  if (response.ok) return data
  if (response.status === 401 && user) {
    user = null
    render()
  }
  throw new ApiError(response.status, capital(data?.error ?? 'Algo falló en Remo.'))
}

const capital = (text) => text.charAt(0).toUpperCase() + text.slice(1)
const cop = new Intl.NumberFormat('es-CO', { style: 'currency', currency: 'COP', maximumFractionDigits: 0 })
const money = (n) => cop.format(n)
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`

// Los días llegan como AAAA-MM-DD y los instantes como "AAAA-MM-DD HH:MM:SS" en UTC.
const dayFormat = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
const day = (d) => dayFormat.format(new Date(`${d}T00:00:00Z`))
const instant = (t) => new Date(t.replace(' ', 'T') + 'Z')
const time = (t) => instant(t).toLocaleTimeString('es-CO', { hour: 'numeric', minute: '2-digit' })
const dayTime = (t) => instant(t).toLocaleString('es-CO', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })
const daysBetween = (a, b) => Math.round((Date.parse(b) - Date.parse(a)) / 86_400_000)

let toastTimer
function toast(text, bad = false) {
  const el = $('#toast')
  el.textContent = text
  el.className = bad ? 'bad' : ''
  // Como popover queda por encima de un diálogo abierto; volver a abrirlo lo pone de primero.
  el.hidePopover()
  el.showPopover()
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => el.hidePopover(), bad ? 6000 : 3000)
}

// submit arma el manejador de un formulario: bloquea el botón mientras guarda y muestra el error.
function submit(action) {
  return async (event) => {
    event.preventDefault()
    const form = event.currentTarget
    const button = $('button[type=submit]', form)
    if (button.disabled) return
    button.disabled = true
    try {
      await action(Object.fromEntries(new FormData(form)), form)
    } catch (error) {
      toast(error.message, true)
    } finally {
      button.disabled = false
    }
  }
}

const field = (label, props = {}, hint) => h('label', {}, label, h('input', props), hint && h('small', {}, hint))
const button = (text, kind = '') => h('button', { type: 'submit', className: kind }, text)
const select = (label, name, options, value) =>
  h('label', {}, label, h('select', { name }, options.map(([v, text]) => h('option', { value: v, selected: String(v) === String(value) }, text))))
const pesos = (label, name, value = '') =>
  field(label, { name, type: 'number', min: 0, step: 1, required: true, inputMode: 'numeric', value })

function dialog(title, form) {
  const el = h('dialog', { onclose: () => el.remove() }, h('h2', {}, title), form)
  form.append(h('button', { type: 'button', className: 'quiet', onclick: () => el.close() }, 'Volver'))
  document.body.append(el)
  el.showModal()
  return el
}

// askReason pide el motivo de algo que no se puede deshacer.
function askReason(title, warning, action, confirmText) {
  const el = dialog(
    title,
    h('form', { onsubmit: submit(async ({ reason }) => { await action(reason); el.close() }) },
      warning && h('p', {}, warning),
      field('Motivo', { name: 'reason', required: true, maxLength: 200, autocomplete: 'off' }),
      button(confirmText, 'danger')),
  )
}

const methods = [['efectivo', 'Efectivo'], ['transferencia', 'Transferencia'], ['tarjeta', 'Tarjeta']]
const methodName = Object.fromEntries(methods)

const reasons = {
  vigente: 'Al día',
  gracia: 'Venció, está en días de gracia',
  vencida: 'Mensualidad vencida',
  congelada: 'Mensualidad congelada',
  sin_entradas: 'Ya gastó sus entradas',
  por_empezar: 'Su mensualidad no ha empezado',
  sin_mensualidad: 'No tiene mensualidad',
  no_registrado: 'Cédula no registrada',
  apertura_manual: 'Apertura desde recepción',
  falla_torniquete: 'El torniquete no respondió',
}

const photo = (member, className) =>
  member?.photo
    ? h('img', { src: `/photos/${member.photo}`, alt: '', className })
    : h('div', { className: `${className} no-photo`, ariaHidden: 'true' }, member ? initials(member.full_name) : '?')
const initials = (name) => name.split(' ').slice(0, 2).map((w) => w[0]).join('').toUpperCase()

// --- Estado y navegación ---

let user = null
let today = ''
let stream = null
const isAdmin = () => user?.role === 'admin'

const pages = [
  ['', 'Recepción', reception],
  ['socios', 'Socios', members],
  ['caja', 'Caja', cash],
  ['ingresos', 'Ingresos', entries],
  ['ajustes', 'Ajustes', settings, isAdmin],
]

async function start() {
  try {
    const session = await api('GET', '/api/session')
    user = session.user ?? null
    today = session.today
    if (user) render()
    else enterPage(session.needs_setup)
  } catch (error) {
    $('#app').replaceChildren(h('main', { className: 'enter' }, h('p', {}, error.message), h('button', { onclick: start }, 'Reintentar')))
  }
}

function render() {
  stream?.close()
  stream = null
  if (!user) return void start()
  const [path, id] = location.hash.replace(/^#\/?/, '').split('/')
  const page = pages.find(([p, , , allowed]) => p === path && (!allowed || allowed())) ?? pages[0]
  const main = h('main', {})
  $('#app').replaceChildren(
    h('header', { className: 'top' },
      h('a', { href: '#/', className: 'brand' }, 'Remo'),
      h('nav', {}, pages.filter(([, , , allowed]) => !allowed || allowed()).map(([p, name]) =>
        h('a', { href: `#/${p}`, 'aria-current': p === page[0] ? 'page' : undefined }, name))),
      h('button', { className: 'quiet', onclick: leave }, `Salir (${user.username})`)),
    main,
  )
  show(main, () => page[2](main, id))
}

// show pinta una página y, si falla al cargar, lo dice en su lugar.
async function show(main, page) {
  try {
    await page()
  } catch (error) {
    main.replaceChildren(h('p', { className: 'empty' }, error.message))
  }
}

async function leave() {
  await api('POST', '/api/logout').catch(() => {})
  user = null
  location.hash = ''
  start()
}

function enterPage(needsSetup) {
  const form = h('form', {
    onsubmit: submit(async (data) => {
      user = await api('POST', needsSetup ? '/api/setup' : '/api/login', data)
      start()
    }),
  },
    field('Usuario', { name: 'username', required: true, autocomplete: 'username', autofocus: true }),
    field('Contraseña', { name: 'password', type: 'password', required: true, minLength: needsSetup ? 8 : 0, autocomplete: needsSetup ? 'new-password' : 'current-password' },
      needsSetup && 'Mínimo 8 caracteres. Anótala: no hay cómo recuperarla.'),
    button(needsSetup ? 'Crear administrador' : 'Entrar'))
  $('#app').replaceChildren(h('main', { className: 'enter' },
    h('h1', { className: 'brand' }, 'Remo'),
    needsSetup && h('p', {}, 'Es la primera vez. Crea el usuario que va a administrar el gimnasio.'),
    form))
  $('input', form).focus()
}

// --- Recepción ---

async function reception(main) {
  const verdict = h('section', { className: 'verdict idle', ariaLive: 'assertive' }, h('p', { className: 'word' }, 'Listo'), h('p', {}, 'Escribe la cédula y oprime Enter.'))
  const list = h('ol', { className: 'log' })
  const input = h('input', { name: 'document_id', required: true, inputMode: 'numeric', autocomplete: 'off', placeholder: 'Cédula', ariaLabel: 'Cédula' })
  const seen = new Set()

  const add = (entry, announce) => {
    if (seen.has(entry.id)) return
    seen.add(entry.id)
    if (announce) showVerdict(verdict, entry)
    list.prepend(logRow(entry))
    while (list.children.length > 12) list.lastChild.remove()
  }

  main.className = 'reception'
  main.append(
    h('form', { className: 'keypad', onsubmit: submit(async (data, form) => {
      form.reset()
      input.focus()
      add(await api('POST', '/api/access', data), true)
    }) }, input, button('Ingresar')),
    verdict,
    h('section', { className: 'recent' },
      h('div', { className: 'row' }, h('h2', {}, 'Hoy'), h('button', { className: 'quiet', onclick: () =>
        askReason('Abrir sin cédula', null, async (reason) => add(await api('POST', '/api/access/open', { reason }), true), 'Abrir torniquete') }, 'Abrir sin cédula')),
      list),
  )
  input.focus()

  stream = new EventSource('/api/access/stream')
  stream.onmessage = (event) => add(JSON.parse(event.data), true)
  const todays = await api('GET', '/api/access')
  for (const entry of todays.slice(0, 12).reverse()) add(entry, false)
}

function showVerdict(el, entry) {
  const m = entry.membership
  const left = m && daysBetween(today, m.ends_at)
  const owes = m && m.price - m.paid
  el.className = `verdict ${entry.allowed ? 'yes' : 'no'}`
  el.replaceChildren(
    entry.reason === 'apertura_manual' ? '' : photo(entry.member, 'face'),
    h('div', {},
      h('p', { className: 'word' }, entry.allowed ? 'Pasa' : 'No pasa'),
      h('p', { className: 'who' }, entry.member?.full_name ?? (entry.document_id || entry.detail)),
      h('p', {}, reasons[entry.reason]),
      m && entry.allowed && h('p', {}, `${m.plan_name}, hasta el ${day(m.ends_at)}`,
        entry.reason === 'vigente' && left <= 5 && (left === 0 ? '. Vence hoy' : `. Le quedan ${plural(left, 'día', 'días')}`)),
      m?.sessions_total && h('p', {}, `Entradas: ${m.sessions_used} de ${m.sessions_total}`),
      m && !entry.allowed && h('p', {}, entry.reason === 'por_empezar' ? `Empieza el ${day(m.starts_at)}`
        : entry.reason === 'congelada' ? `Desde el ${day(m.frozen_on)}`
        : `${left < 0 ? 'Venció' : 'Vence'} el ${day(m.ends_at)}`),
      owes > 0 && h('p', { className: 'owes' }, `Debe ${money(owes)}`),
      entry.member?.notes && h('p', {}, entry.member.notes),
      entry.member
        ? h('a', { href: `#/socios/${entry.member.id}` }, 'Ver socio')
        : entry.reason === 'no_registrado' && h('a', { href: '#/socios', onclick: () => (newDocument = entry.document_id) }, 'Registrarlo')))
}

const logRow = (e) =>
  h('li', { className: e.allowed ? '' : 'denied' },
    h('time', {}, time(e.at)),
    h('span', {}, e.member ? h('a', { href: `#/socios/${e.member.id}` }, e.member.full_name) : e.document_id || 'Sin cédula'),
    h('span', { className: 'why' }, e.detail || reasons[e.reason]))

// --- Socios ---

let newDocument = null

async function members(main, id) {
  if (id) return memberPage(main, id)
  const results = h('ul', { className: 'people' })
  const search = h('input', { type: 'search', placeholder: 'Nombre o cédula', ariaLabel: 'Buscar socio', autocomplete: 'off' })
  let latest = 0
  const load = async () => {
    const turn = ++latest
    const found = await api('GET', `/api/members?q=${encodeURIComponent(search.value)}`)
    if (turn !== latest) return // llegó tarde: ya se escribió otra cosa
    results.replaceChildren(...found.map((m) =>
      h('li', {}, h('a', { href: `#/socios/${m.id}` }, photo(m, 'thumb'), h('span', {}, h('strong', {}, m.full_name), h('small', {}, m.document_id))))))
    if (!found.length) results.append(h('li', { className: 'empty' }, search.value ? 'Nadie coincide con esa búsqueda.' : 'Todavía no hay socios.'))
    if (found.length === 50) results.append(h('li', { className: 'empty' }, 'Hay más. Escribe parte del nombre o la cédula.'))
  }
  search.addEventListener('input', () => load().catch((e) => toast(e.message, true)))
  main.append(
    h('div', { className: 'row' }, h('h1', {}, 'Socios'), h('button', { onclick: () => memberForm() }, 'Nuevo socio')),
    search, results)
  search.focus()
  if (newDocument) {
    memberForm(undefined, newDocument)
    newDocument = null
  }
  await load()
}

function memberForm(member, documentId = '') {
  const el = dialog(member ? 'Datos del socio' : 'Nuevo socio',
    h('form', { onsubmit: submit(async (data) => {
      const saved = await api(member ? 'PUT' : 'POST', member ? `/api/members/${member.id}` : '/api/members', data)
      el.close()
      toast('Guardado.')
      if (member) render()
      else location.hash = `#/socios/${saved.id}`
    }) },
      field('Cédula', { name: 'document_id', required: true, inputMode: 'numeric', autocomplete: 'off', value: member?.document_id ?? documentId }),
      field('Nombre completo', { name: 'full_name', required: true, maxLength: 120, autocomplete: 'off', value: member?.full_name ?? '' }),
      field('Teléfono', { name: 'phone', type: 'tel', maxLength: 30, autocomplete: 'off', value: member?.phone ?? '' }),
      field('Nota para recepción', { name: 'notes', maxLength: 300, autocomplete: 'off', value: member?.notes ?? '' }, 'Se muestra cuando ingresa.'),
      button('Guardar')))
}

async function memberPage(main, id) {
  const [data, plans] = await Promise.all([api('GET', `/api/members/${id}`), api('GET', '/api/plans')])
  const { member, memberships, payments, entries: visits } = data
  const act = async (path, body) => {
    await api('POST', path, body)
    render()
  }

  const file = h('input', { type: 'file', accept: 'image/jpeg,image/png,image/webp', hidden: true, onchange: async () => {
    try {
      if (!file.files[0]) return
      await api('PUT', `/api/members/${id}/photo`, file.files[0])
      render()
    } catch (error) {
      toast(error.message, true)
    }
  } })

  main.append(
    h('a', { href: '#/socios' }, 'Todos los socios'),
    h('section', { className: 'profile' },
      photo(member, 'face'),
      h('div', {},
        h('h1', {}, member.full_name),
        h('p', {}, `Cédula ${member.document_id}`, member.phone && `. Teléfono ${member.phone}`),
        member.notes && h('p', {}, member.notes),
        h('p', { className: `state ${data.allowed ? 'yes' : 'no'}` }, reasons[data.status], data.current && data.allowed && `, hasta el ${day(data.current.ends_at)}`),
        h('div', { className: 'row start' },
          h('button', { onclick: () => sellForm(member, plans, data.next_start) }, 'Vender mensualidad'),
          h('button', { className: 'quiet', onclick: () => memberForm(member) }, 'Editar datos'),
          h('button', { className: 'quiet', onclick: () => file.click() }, member.photo ? 'Cambiar foto' : 'Poner foto'), file))),

    h('h2', {}, 'Mensualidades'),
    memberships.length === 0 ? h('p', { className: 'empty' }, 'No ha comprado ninguna.') : h('ul', { className: 'cards' }, memberships.map((m) => {
      const owes = m.price - m.paid
      const current = m.starts_at <= today && m.ends_at >= today
      return h('li', { className: m.cancelled ? 'off' : '' },
        h('div', {},
          h('strong', {}, m.plan_name), ` del ${day(m.starts_at)} al ${day(m.ends_at)}`,
          m.sessions_total && h('p', {}, `Entradas: ${m.sessions_used} de ${m.sessions_total}`),
          m.frozen_on && h('p', {}, `Congelada desde el ${day(m.frozen_on)}. Al descongelar se le devuelven los días.`),
          m.cancelled ? h('p', {}, `Anulada: ${m.cancel_reason}`) : m.price > 0 && h('p', { className: owes > 0 ? 'owes' : '' }, owes > 0 ? `Debe ${money(owes)} de ${money(m.price)}` : `Pagada, ${money(m.price)}`)),
        !m.cancelled && h('div', { className: 'row' },
          owes > 0 && h('button', { className: 'small', onclick: () => payForm(m, owes) }, 'Abonar'),
          m.frozen_on
            ? h('button', { className: 'small', onclick: guard(() => act(`/api/memberships/${m.id}/unfreeze`)) }, 'Descongelar')
            : current && h('button', { className: 'small quiet', onclick: guard(() => act(`/api/memberships/${m.id}/freeze`)) }, 'Congelar'),
          isAdmin() && h('button', { className: 'small quiet', onclick: () => askReason('Anular mensualidad',
            m.paid > 0 ? `También se anulan sus pagos, ${money(m.paid)}, y salen de la caja de hoy.` : null,
            (reason) => act(`/api/memberships/${m.id}/cancel`, { reason }), 'Anular mensualidad') }, 'Anular')))
    })),

    h('h2', {}, 'Pagos'),
    payments.length === 0 ? h('p', { className: 'empty' }, 'No hay pagos.') : paymentTable(payments, false),
    h('h2', {}, 'Últimos ingresos'),
    visits.length === 0 ? h('p', { className: 'empty' }, 'No ha venido.') : h('ol', { className: 'log' }, visits.map((e) =>
      h('li', { className: e.allowed ? '' : 'denied' }, h('time', {}, dayTime(e.at)), h('span', { className: 'why' }, reasons[e.reason])))),
  )
}

// guard muestra el error de un botón suelto.
const guard = (action) => async (event) => {
  const el = event.currentTarget
  el.disabled = true
  try {
    await action()
  } catch (error) {
    toast(error.message, true)
    el.disabled = false
  }
}

function sellForm(member, plans, start) {
  const active = plans.filter((p) => p.active)
  if (!active.length) return toast(isAdmin() ? 'Primero crea un plan en Ajustes.' : 'No hay planes. Pídele al administrador que cree uno.', true)
  const paid = pesos('Cuánto paga ahora', 'paid', active[0].price)
  const plan = select('Plan', 'plan_id', active.map((p) => [p.id, `${p.name}, ${money(p.price)}`]))
  $('select', plan).addEventListener('change', (e) => ($('input', paid).value = active.find((p) => p.id === Number(e.target.value)).price))
  const el = dialog(`Vender a ${member.full_name}`,
    h('form', { onsubmit: submit(async (data) => {
      const sold = await api('POST', '/api/memberships', { member_id: member.id, plan_id: Number(data.plan_id), paid: Number(data.paid), method: data.method })
      el.close()
      toast(`${sold.plan_name}: del ${day(sold.starts_at)} al ${day(sold.ends_at)}.`)
      render()
    }) },
      plan,
      h('p', {}, start > today ? `Empieza el ${day(start)}, cuando se acaba la que tiene.` : 'Empieza hoy.'),
      paid,
      h('small', {}, 'Si paga menos, el resto queda como deuda.'),
      select('Cómo paga', 'method', methods),
      button('Vender')))
}

function payForm(membership, owes) {
  const el = dialog('Abonar',
    h('form', { onsubmit: submit(async (data) => {
      await api('POST', `/api/memberships/${membership.id}/payments`, { amount: Number(data.amount), method: data.method })
      el.close()
      toast('Pago registrado.')
      render()
    }) },
      h('p', {}, `Debe ${money(owes)}.`),
      pesos('Cuánto paga', 'amount', owes),
      select('Cómo paga', 'method', methods),
      button('Registrar pago')))
}

const paymentTable = (payments, withMember) =>
  h('div', { className: 'scroll' }, h('table', {},
    h('thead', {}, h('tr', {}, ['Fecha', withMember && 'Socio', 'Plan', 'Cómo', 'Recibió', 'Valor', ''].filter((t) => t !== false).map((t) => h('th', { className: t === 'Valor' ? 'num' : '' }, t)))),
    h('tbody', {}, payments.map((p) =>
      h('tr', { className: p.voided_at ? 'off' : '' },
        h('td', {}, dayTime(p.paid_at)),
        withMember && h('td', {}, h('a', { href: `#/socios/${p.member_id}` }, p.member_name)),
        h('td', {}, p.plan_name),
        h('td', {}, methodName[p.method]),
        h('td', {}, p.user),
        h('td', { className: 'num' }, money(p.amount)),
        h('td', {}, p.voided_at
          ? `Anulado el ${dayTime(p.voided_at)} por ${p.voided_by || 'otro sistema'}: ${p.void_reason}`
          : isAdmin() && h('button', { className: 'small quiet', onclick: () =>
              askReason('Anular pago', `Son ${money(p.amount)}. Salen de la caja de hoy y el socio vuelve a deberlos.`, async (reason) => {
                await api('POST', `/api/payments/${p.id}/void`, { reason })
                render()
              }, 'Anular pago') }, 'Anular')))))))

// --- Caja e ingresos ---

const pickDay = (value, page) =>
  h('label', { className: 'inline' }, 'Día', h('input', { type: 'date', value, max: today, onchange: (e) => e.target.value && (location.hash = `#/${page}/${e.target.value}`) }))

async function cash(main, date = today) {
  const report = await api('GET', `/api/cash?date=${date}`)
  main.append(
    h('div', { className: 'row' }, h('h1', {}, 'Caja'), pickDay(date, 'caja')),
    h('dl', { className: 'totals' },
      methods.map(([key, name]) => h('div', {}, h('dt', {}, name), h('dd', {}, money(report.by_method[key])))),
      h('div', { className: 'total' }, h('dt', {}, 'Total'), h('dd', {}, money(report.total)))),
    h('h2', {}, 'Recibido'),
    report.received.length ? paymentTable(report.received, true) : h('p', { className: 'empty' }, 'No entró plata este día.'),
    report.voided.length > 0 && h('h2', {}, 'Anulado este día'),
    report.voided.length > 0 && paymentTable(report.voided, true))
}

async function entries(main, date = today) {
  const list = await api('GET', `/api/access?date=${date}`)
  const people = new Set(list.filter((e) => e.allowed && e.member).map((e) => e.member.id)).size
  const denied = list.filter((e) => !e.allowed).length
  main.append(
    h('div', { className: 'row' }, h('h1', {}, 'Ingresos'), pickDay(date, 'ingresos')),
    h('p', {}, `${plural(people, 'socio vino', 'socios vinieron')}. ${plural(denied, 'intento negado', 'intentos negados')}.`),
    list.length ? h('ol', { className: 'log' }, list.map(logRow)) : h('p', { className: 'empty' }, 'No hay ingresos este día.'))
}

// --- Ajustes ---

const kinds = [['mes', 'Meses'], ['dias', 'Días'], ['sesiones', 'Entradas']]
const planLength = (p) =>
  p.kind === 'mes' ? plural(p.quantity, 'mes', 'meses')
  : p.kind === 'dias' ? plural(p.quantity, 'día', 'días')
  : `${plural(p.quantity, 'entrada', 'entradas')} para gastar en ${plural(p.valid_days, 'día', 'días')}`

async function settings(main) {
  const [plans, users, { grace_days }] = await Promise.all([api('GET', '/api/plans'), api('GET', '/api/users'), api('GET', '/api/settings')])
  main.append(
    h('h1', {}, 'Ajustes'),
    h('div', { className: 'row' }, h('h2', {}, 'Planes'), h('button', { onclick: () => planForm() }, 'Nuevo plan')),
    plans.length === 0 ? h('p', { className: 'empty' }, 'Crea el primer plan para poder vender.') : h('ul', { className: 'cards' }, plans.map((p) =>
      h('li', { className: p.active ? '' : 'off' },
        h('div', {}, h('strong', {}, p.name), h('p', {}, `${money(p.price)}, ${planLength(p)}`, !p.active && '. Ya no se vende')),
        h('button', { className: 'small quiet', onclick: () => planForm(p) }, 'Editar')))),

    h('h2', {}, 'Días de gracia'),
    h('form', { className: 'inline-form', onsubmit: submit(async (data) => {
      await api('PUT', '/api/settings', { grace_days: Number(data.grace_days) })
      toast('Guardado.')
    }) },
      field('Días que puede entrar después de vencer', { name: 'grace_days', type: 'number', min: 0, max: 30, required: true, value: grace_days }),
      button('Guardar')),

    h('div', { className: 'row' }, h('h2', {}, 'Usuarios'), h('button', { onclick: () => userForm() }, 'Nuevo usuario')),
    h('ul', { className: 'cards' }, users.map((u) =>
      h('li', { className: u.active ? '' : 'off' },
        h('div', {}, h('strong', {}, u.username), h('p', {}, u.role === 'admin' ? 'Administrador' : 'Recepción', !u.active && '. Desactivado')),
        h('button', { className: 'small quiet', onclick: () => userForm(u) }, 'Editar')))))
}

function planForm(plan) {
  const kind = select('Se cobra por', 'kind', kinds, plan?.kind ?? 'mes')
  const valid = field('Días para gastarlas', { name: 'valid_days', type: 'number', min: 1, max: 1000, value: plan?.valid_days || 30 })
  const sync = () => (valid.hidden = $('select', kind).value !== 'sesiones')
  kind.addEventListener('change', sync)
  sync()
  const el = dialog(plan ? 'Editar plan' : 'Nuevo plan',
    h('form', { onsubmit: submit(async (data) => {
      await api(plan ? 'PUT' : 'POST', plan ? `/api/plans/${plan.id}` : '/api/plans', {
        name: data.name, price: Number(data.price), kind: data.kind, quantity: Number(data.quantity),
        valid_days: Number(data.valid_days), active: data.active === 'on',
      })
      el.close()
      render()
    }) },
      field('Nombre', { name: 'name', required: true, maxLength: 60, autocomplete: 'off', value: plan?.name ?? '' }),
      pesos('Precio', 'price', plan?.price ?? ''),
      kind,
      field('Cuántos', { name: 'quantity', type: 'number', min: 1, max: 1000, required: true, value: plan?.quantity ?? 1 }),
      valid,
      h('label', { className: 'check' }, h('input', { type: 'checkbox', name: 'active', checked: plan?.active ?? true }), 'Se puede vender'),
      plan && h('small', {}, 'Lo que ya se vendió conserva su precio y sus fechas.'),
      button('Guardar')))
}

function userForm(u) {
  const el = dialog(u ? `Usuario ${u.username}` : 'Nuevo usuario',
    h('form', { onsubmit: submit(async (data) => {
      const body = { role: data.role, password: data.password, active: u ? data.active === 'on' : true }
      await api(u ? 'PUT' : 'POST', u ? `/api/users/${u.id}` : '/api/users', u ? body : { ...body, username: data.username })
      el.close()
      toast('Guardado.')
      render()
    }) },
      !u && field('Usuario', { name: 'username', required: true, minLength: 3, maxLength: 30, autocomplete: 'off' }),
      select('Puede', 'role', [['recepcion', 'Atender recepción'], ['admin', 'Administrar todo']], u?.role ?? 'recepcion'),
      field(u ? 'Contraseña nueva' : 'Contraseña', { name: 'password', type: 'password', minLength: 8, required: !u, autocomplete: 'new-password' }, u && 'Déjala vacía para no cambiarla.'),
      u && h('label', { className: 'check' }, h('input', { type: 'checkbox', name: 'active', checked: u.active }), 'Puede entrar a Remo'),
      button('Guardar')))
}

// La recepción queda abierta días enteros: al cambiar la fecha hay que refrescarla.
setInterval(async () => {
  const session = await api('GET', '/api/session').catch(() => null)
  if (session && user && session.today !== today) {
    today = session.today
    if (!$('dialog')) render()
  }
}, 60_000)

window.addEventListener('hashchange', render)
start()
