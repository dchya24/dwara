import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { ask, toast } from './notify'

/** The split gate of the logo, without its tile so it sits on any surface. */
export function Mark({ className }: { className?: string }) {
  return (
    <svg viewBox="26 24 76 84" fill="none" stroke="var(--color-bronze)" strokeWidth="4" strokeLinejoin="round" className={className} aria-hidden="true">
      <path d="M52 104V28L46 32V42H40V50H36V58H32V104H52Z" />
      <path d="M76 104V28L82 32V42H88V50H92V58H96V104H76Z" />
      <circle cx="64" cy="64" r="5" fill="var(--color-signal)" stroke="none" />
    </svg>
  )
}

export function Brand() {
  return (
    <span className="flex items-center gap-2.5">
      <Mark className="h-7" />
      <span className="wordmark text-xl">dwara</span>
    </span>
  )
}

/** Teal is reserved for things that are actually live. */
export function Status({ on, bad, children }: { on: boolean; bad?: boolean; children: ReactNode }) {
  return (
    <span className={`inline-flex items-center gap-2 whitespace-nowrap ${on ? 'text-signal' : bad ? 'text-danger' : 'text-muted'}`}>
      <span className="size-1.5 rounded-full bg-current" />{children}
    </span>
  )
}

export function Page({ title, note, actions, children }: { title: string; note?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="space-y-14">
      <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
        <div>
          <h1 className="text-4xl">{title}</h1>
          {note && <p className="mt-1.5 max-w-prose text-muted">{note}</p>}
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </header>
      {children}
    </div>
  )
}

export function Section({ title, note, actions, children }: { title: string; note?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section>
      <div className="mb-4 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
        <div>
          <h2 className="text-2xl">{title}</h2>
          {note && <p className="mt-0.5 max-w-prose text-muted">{note}</p>}
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  )
}

/** num: right-aligned figures; minor: hidden on phones; act: the row's menu. */
export type Col = string | { label: string; num?: boolean; minor?: boolean; act?: boolean }

export function Table({ head, rows, empty = 'Belum ada data.', onRow }: {
  head: Col[]; rows?: ReactNode[][]; empty?: ReactNode; onRow?: (i: number) => void
}) {
  if (!rows) return <p className="text-muted">Memuat…</p>
  if (rows.length === 0) return <p className="text-muted">{empty}</p>
  const cols = head.map((h) => (typeof h === 'string' ? { label: h } : h))
  const cls = cols.map((c) => [c.num && 'num', c.minor && 'minor', c.act && 'act'].filter(Boolean).join(' ') || undefined)
  return (
    <div className="md:overflow-x-auto">
      <table>
        <thead><tr>{cols.map((c, j) => <th key={j} className={cls[j]}>{c.act ? <span className="sr-only">{c.label}</span> : c.label}</th>)}</tr></thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i} className={onRow && 'row-link'} onClick={onRow && (() => onRow(i))}>
              {r.map((c, j) => (
                <td key={j} className={cls[j]} data-label={cols[j].label}>
                  {onRow && j === 0 ? <button type="button" className="cursor-pointer text-left whitespace-nowrap" onClick={(e) => { e.stopPropagation(); onRow(i) }}>{c}</button> : c}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export type MenuItem = { label: string; run: () => void; confirm?: string }

/** Row actions behind one button; items with `confirm` ask first. */
export function Menu({ label, items }: { label: string; items: MenuItem[] }) {
  const id = useId()
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (!open) return
    const close = () => menu.current?.hidePopover()
    window.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    return () => { window.removeEventListener('scroll', close, true); window.removeEventListener('resize', close) }
  }, [open])
  const place = () => {
    const r = button.current!.getBoundingClientRect()
    const s = menu.current!.style
    const up = r.bottom + items.length * 36 + 24 > innerHeight
    s.right = `${document.documentElement.clientWidth - r.right}px`
    s.top = up ? 'auto' : `${r.bottom + 4}px`
    s.bottom = up ? `${innerHeight - r.top + 4}px` : 'auto'
  }
  return (
    <>
      <button ref={button} className="icon-btn" popoverTarget={id} aria-label={`Tindakan untuk ${label}`} aria-expanded={open}>
        <svg width="16" height="16" fill="currentColor" aria-hidden="true"><circle cx="8" cy="2.5" r="1.5" /><circle cx="8" cy="8" r="1.5" /><circle cx="8" cy="13.5" r="1.5" /></svg>
      </button>
      <div ref={menu} id={id} popover="auto" className="menu"
        onBeforeToggle={(e) => e.newState === 'open' && place()} onToggle={(e) => setOpen(e.newState === 'open')}>
        {items.map((m) => (
          <button key={m.label} className={m.confirm ? 'text-danger' : ''} onClick={async () => {
            menu.current?.hidePopover()
            if (!m.confirm || await ask(m.confirm, m.label)) m.run()
          }}>{m.label}</button>
        ))}
      </div>
    </>
  )
}

export function Segment<T extends string>({ label, options, value, onChange }: {
  label: string; options: readonly (readonly [T, string])[]; value: T; onChange: (v: T) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex max-w-full gap-5 overflow-x-auto">
      {options.map(([v, text]) => (
        <button key={v} type="button" aria-pressed={v === value} onClick={() => onChange(v)}
          className={`min-h-9 cursor-pointer whitespace-nowrap ${v === value ? 'font-medium text-bronze' : 'text-muted hover:text-cream'}`}>{text}</button>
      ))}
    </div>
  )
}

export async function copy(text: string) {
  // Plain http on a LAN address has no clipboard API, hence the old command as fallback.
  const ok = await navigator.clipboard?.writeText(text).then(() => true, () => false) || copyFallback(text)
  if (ok) toast('Disalin')
  else toast('Tidak bisa menyalin. Pilih teksnya lalu salin manual.', true)
}

function copyFallback(text: string) {
  const t = document.createElement('textarea')
  t.value = text
  ;(document.querySelector('dialog[open]') ?? document.body).append(t)
  t.select()
  const ok = document.execCommand('copy')
  t.remove()
  return ok
}

export type Field = {
  name: string
  label: string
  hint?: string
  type?: 'text' | 'password' | 'number' | 'select' | 'multiselect' | 'checkbox' | 'lines' | 'datetime-local'
  options?: { value: string; label: string }[]
  quickOptions?: string[]
  placeholder?: string
  required?: boolean
  allowCustom?: boolean
  loading?: boolean
  empty?: string
}
export type Values = Record<string, any>

export function Labeled({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1.5 block font-medium">{label}</span>
      {children}
      {hint && <span className="mt-1.5 block break-words text-muted">{hint}</span>}
    </label>
  )
}

export function matchesPattern(pattern: string, s: string) {
  const parts = pattern.split('*')
  if (parts.length === 1) return pattern === s
  if (!s.startsWith(parts[0])) return false
  let rest = s.slice(parts[0].length)
  for (let i = 1; i < parts.length - 1; i++) {
    const idx = rest.indexOf(parts[i])
    if (idx < 0) return false
    rest = rest.slice(idx + parts[i].length)
  }
  return rest.endsWith(parts[parts.length - 1])
}

function OptionLabel({ text }: { text: string }) {
  const slash = text.indexOf('/')
  if (slash <= 0) return <>{text}</>
  return <><span className="text-muted">{text.slice(0, slash + 1)}</span>{text.slice(slash + 1)}</>
}

export function MultiSelect({ label, hint, placeholder, options, quickOptions = [], value, allowCustom, loading, empty, onChange }: {
  label: string; hint?: string; placeholder?: string; options: { value: string; label: string }[]; quickOptions?: string[]
  value: string[]; allowCustom?: boolean; loading?: boolean; empty?: string; onChange: (v: string[]) => void
}) {
  const labelId = useId()
  const [query, setQuery] = useState('')
  const trimmed = query.trim()
  const q = trimmed.toLowerCase()
  const selectedSet = new Set(value)
  const wildcards = value.filter((v) => v.includes('*'))
  const filtered = options.filter((o) => !q || o.label.toLowerCase().includes(q) || o.value.toLowerCase().includes(q))
  const unselectedFiltered = filtered.filter((o) => !selectedSet.has(o.value))
  const shownQuick = quickOptions.filter((p) => !q || p.toLowerCase().includes(q))
  const exactOption = options.find((o) => o.value === trimmed)
  const canAddCustom = !!allowCustom && !!trimmed && !selectedSet.has(trimmed) && !exactOption

  const toggle = (item: string) => onChange(selectedSet.has(item) ? value.filter((x) => x !== item) : [...value, item])
  const addCustom = () => {
    if (!trimmed) return
    if (!selectedSet.has(trimmed)) onChange([...value, trimmed])
    setQuery('')
  }

  return (
    <div role="group" aria-labelledby={labelId} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span id={labelId} className="font-medium">{label}</span>
        <div className="flex items-center gap-3 text-xs">
          {unselectedFiltered.length > 0 && (
            <button type="button" className="link" onClick={() => onChange(Array.from(new Set([...value, ...unselectedFiltered.map((o) => o.value)])))}>
              Pilih semua ({unselectedFiltered.length})
            </button>
          )}
          {value.length > 0 && (
            <button type="button" className="link" onClick={() => onChange([])}>Kosongkan ({value.length})</button>
          )}
        </div>
      </div>

      {value.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {value.map((item) => (
            <span key={item} className="inline-flex max-w-full items-center gap-1 rounded-md border border-bronze/40 bg-bronze/12 py-0.5 pl-2 pr-1 font-mono text-xs text-cream">
              <span className="truncate">{item}</span>
              <button type="button" className="inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted transition-colors hover:bg-cream/10 hover:text-cream"
                aria-label={`Hapus ${item}`} onClick={() => toggle(item)}>×</button>
            </span>
          ))}
        </div>
      )}

      <input className="input" type="text" aria-label={`Cari ${label}`}
        placeholder={placeholder ?? (allowCustom ? 'Cari atau ketik pola…' : 'Cari…')}
        value={query} onChange={(e) => setQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter') return
          e.preventDefault()
          if (!trimmed) return
          if (exactOption) {
            if (!selectedSet.has(exactOption.value)) onChange([...value, exactOption.value])
            setQuery('')
          } else if (allowCustom) {
            addCustom()
          } else if (filtered.length === 1) {
            if (!selectedSet.has(filtered[0].value)) onChange([...value, filtered[0].value])
            setQuery('')
          }
        }} />

      {shownQuick.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-xs text-muted">Provider:</span>
          {shownQuick.map((p) => {
            const active = selectedSet.has(p)
            return (
              <button key={p} type="button" aria-pressed={active} onClick={() => toggle(p)}
                className={`cursor-pointer rounded-md border px-2 py-0.5 font-mono text-xs transition-colors ${active ? 'border-bronze bg-bronze/15 text-cream' : 'border-line bg-bg text-muted hover:border-cream/25 hover:text-cream'}`}>
                {p}
              </button>
            )
          })}
        </div>
      )}

      {loading ? (
        <p className="rounded-md border border-line bg-bg px-3 py-2.5 text-muted">Memuat daftar…</p>
      ) : (
        <ul className="max-h-48 divide-y divide-line overflow-y-auto rounded-md border border-line bg-bg">
          {canAddCustom && (
            <li>
              <button type="button" className="flex min-h-9 w-full cursor-pointer items-center gap-2 px-3 py-1.5 text-left font-mono text-[13px] text-bronze transition-colors hover:bg-cream/4"
                onClick={addCustom}>
                <span>{trimmed.includes('*') ? `+ Tambah pola “${trimmed}”` : `+ Tambah “${trimmed}”`}</span>
              </button>
            </li>
          )}
          {filtered.length === 0 && !canAddCustom && (
            <li className="px-3 py-2.5 text-muted">{options.length === 0 ? (empty ?? 'Belum ada pilihan.') : 'Tidak ada pilihan yang cocok.'}</li>
          )}
          {filtered.map((o) => {
            const checked = selectedSet.has(o.value)
            const coveredBy = !checked ? wildcards.find((w) => matchesPattern(w, o.value)) : undefined
            return (
              <li key={o.value}>
                <label className="flex min-h-9 cursor-pointer items-center justify-between gap-2 px-3 py-1.5 font-mono text-[13px] transition-colors hover:bg-cream/4">
                  <span className="flex min-w-0 items-center gap-2.5">
                    <input type="checkbox" className="size-4 shrink-0" checked={checked} onChange={() => toggle(o.value)} />
                    <span className="truncate"><OptionLabel text={o.label} /></span>
                  </span>
                  {coveredBy && <span className="shrink-0 font-sans text-xs text-muted">via {coveredBy}</span>}
                </label>
              </li>
            )
          })}
        </ul>
      )}

      {hint && <p className="break-words text-muted">{hint}</p>}
    </div>
  )
}

/** A modal form described by a field list. */
export function FormModal({ title, fields, initial, onSubmit, onClose }: {
  title: string; fields: Field[]; initial?: Values
  onSubmit: (v: Values) => Promise<unknown>; onClose: () => void
}) {
  const [v, setV] = useState<Values>(() => {
    const out: Values = {}
    for (const f of fields) {
      const x = initial?.[f.name]
      out[f.name] = f.type === 'checkbox' ? !!x
        : f.type === 'lines' ? (x ?? []).join('\n')
        : f.type === 'multiselect' ? (Array.isArray(x) ? x : [])
        : x ?? (f.type === 'select' ? f.options?.[0]?.value ?? '' : '')
    }
    return out
  })
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    const out: Values = {}
    for (const f of fields) {
      const x = v[f.name]
      if (f.type === 'lines') out[f.name] = String(x).split('\n').map((s) => s.trim()).filter(Boolean)
      else if (f.type === 'multiselect') out[f.name] = Array.from(new Set((Array.isArray(x) ? x : []).map((s) => String(s).trim()).filter(Boolean)))
      else if (f.type === 'number') out[f.name] = x === '' ? undefined : Number(x)
      else out[f.name] = x
    }
    try {
      await onSubmit(out)
      onClose()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={title} onClose={onClose}>
      <form onSubmit={submit} className="space-y-5">
        {fields.map((f) => f.type === 'checkbox' ? (
          <label key={f.name} className="flex min-h-9 cursor-pointer items-center gap-2.5 font-medium">
            <input type="checkbox" className="size-4" checked={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.checked })} />
            {f.label}
          </label>
        ) : f.type === 'multiselect' ? (
          <MultiSelect key={f.name} label={f.label} hint={f.hint} placeholder={f.placeholder}
            options={f.options ?? []} quickOptions={f.quickOptions} value={v[f.name] ?? []}
            allowCustom={f.allowCustom} loading={f.loading} empty={f.empty}
            onChange={(next) => setV({ ...v, [f.name]: next })} />
        ) : (
          <Labeled key={f.name} label={f.label} hint={f.hint}>
            {f.type === 'select' ? (
              <select className="input" value={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.value })}>
                {f.options?.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
              </select>
            ) : f.type === 'lines' ? (
              <textarea className="input font-mono" rows={4} placeholder={f.placeholder} value={v[f.name]}
                onChange={(e) => setV({ ...v, [f.name]: e.target.value })} />
            ) : (
              <input className="input" type={f.type ?? 'text'} required={f.required} placeholder={f.placeholder}
                autoComplete={f.type === 'password' ? 'new-password' : 'off'} value={v[f.name]}
                onChange={(e) => setV({ ...v, [f.name]: e.target.value })} />
            )}
          </Labeled>
        ))}
        {error && <p role="alert" className="text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>Batal</button>
          <button className="btn btn-primary" disabled={busy}>Simpan</button>
        </div>
      </form>
    </Modal>
  )
}

/** Escape and the buttons close it; a click outside only does with `light`, so typed input is safe. */
export function Modal({ title, light, sticky, onClose, children }: {
  title: string; light?: boolean; sticky?: boolean; onClose: () => void; children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { if (!ref.current?.open) ref.current?.showModal() }, [])
  return (
    <dialog ref={ref} className="modal" aria-label={title}
      onCancel={(e) => { e.preventDefault(); if (!sticky) onClose() }}
      onMouseDown={(e) => light && e.target === e.currentTarget && onClose()}>
      <div>
        <div className="mb-5 flex items-center justify-between gap-4">
          <h2 className="text-lg">{title}</h2>
          {!sticky && <button type="button" className="icon-btn -mr-2" aria-label="Tutup" onClick={onClose}>×</button>}
        </div>
        {children}
      </div>
    </dialog>
  )
}

export const num = (n: number) => new Intl.NumberFormat('id-ID').format(Math.round(n))
export const compact = (n: number) => new Intl.NumberFormat('id-ID', { notation: 'compact', maximumFractionDigits: 1 }).format(n)
/** Cents are enough from a dollar up; single requests need more digits. */
export const money = (micros: number) => micros === 0 ? '$0' : '$' + (micros / 1e6).toFixed(Math.abs(micros) >= 1e6 ? 2 : 4)

const parse = (s: string) => new Date(s.includes('T') ? s : s.replace(' ', 'T') + 'Z')
/** Time only for today, date and time otherwise; the full value is in the tooltip. */
export function When({ at }: { at: string }) {
  if (!at || at.startsWith('0001')) return <span className="text-muted">belum pernah</span>
  const d = parse(at)
  const today = d.toDateString() === new Date().toDateString()
  return <time dateTime={d.toISOString()} title={d.toLocaleString('id-ID')} className="whitespace-nowrap tabular-nums">{short(d, today)}</time>
}
const short = (d: Date, today: boolean) => today
  ? d.toLocaleTimeString('id-ID')
  : d.toLocaleString('id-ID', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

/** `bad` is the part of the value that failed. */
export type Point = { label: string; value: number; bad?: number }

/** One series over time. Hover or tap a bar to read it. */
export function Bars({ data, format }: { data: Point[]; format: (n: number) => string }) {
  const [at, setAt] = useState<number | null>(null)
  const peak = data.reduce((a, d, i) => (d.value > data[a].value ? i : a), 0)
  const max = data[peak]?.value || 1
  const shown = data[at ?? peak]
  if (!data.some((d) => d.value > 0)) return <p className="grid h-52 place-items-center rounded-md border border-line text-muted">Tidak ada lalu lintas di rentang ini.</p>
  return (
    <figure>
      <figcaption className="mb-3 text-muted">
        {at === null ? 'Tertinggi ' : ''}<span className="font-medium text-cream tabular-nums">{format(shown.value)}</span> pada {shown.label}{shown.bad ? <span className="text-danger">, {format(shown.bad)} gagal</span> : ''}
      </figcaption>
      <div className={`flex h-60 items-end md:h-80 ${data.length > 100 ? '' : 'gap-0.5'}`} onPointerLeave={() => setAt(null)}>
        {data.map((d, i) => (
          <div key={d.label} className="flex h-full min-w-0 flex-1 items-end" onPointerEnter={() => setAt(i)} onPointerDown={() => setAt(i)}>
            <div className={`flex w-full flex-col bg-signal ${at === null || at === i ? '' : 'opacity-40'}`}
              style={{ height: `${(d.value / max) * 100}%`, minHeight: d.value > 0 ? 2 : 0 }}>
              {!!d.bad && <div className="bg-danger" style={{ height: `${(d.bad / d.value) * 100}%`, minHeight: 2 }} />}
            </div>
          </div>
        ))}
      </div>
      <div className="mt-2 flex justify-between text-muted tabular-nums">
        <span>{data[0].label}</span><span>{data[data.length - 1].label}</span>
      </div>
    </figure>
  )
}
