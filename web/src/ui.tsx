import { useState, type FormEvent, type ReactNode } from 'react'

/** The gate mark and lowercase wordmark. */
export function Brand() {
  return (
    <span className="flex items-center gap-2">
      <img src="/favicon.svg" alt="" className="size-8" />
      <span className="wordmark text-xl">dwara</span>
    </span>
  )
}

/** Teal is reserved for things that are actually live. */
export function Status({ on, children }: { on: boolean; children: ReactNode }) {
  return (
    <span className={`inline-flex items-center gap-1.5 whitespace-nowrap ${on ? 'text-signal' : 'text-muted'}`}>
      <span className="size-1.5 rounded-full bg-current" />{children}
    </span>
  )
}

export function Page({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{title}</h1>
        <div className="flex gap-2">{actions}</div>
      </div>
      {children}
    </div>
  )
}

export function Card({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="card overflow-x-auto">
      {title && <h2 className="mb-2 font-medium">{title}</h2>}
      {children}
    </section>
  )
}

export function Table({ head, rows }: { head: string[]; rows: (ReactNode[] & { key?: never })[] }) {
  return (
    <table>
      <thead><tr>{head.map((h) => <th key={h}>{h}</th>)}</tr></thead>
      <tbody>
        {rows.length === 0 && <tr><td colSpan={head.length} className="text-muted">Belum ada data.</td></tr>}
        {rows.map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j}>{c}</td>)}</tr>)}
      </tbody>
    </table>
  )
}

export type Field = {
  name: string
  label: string
  type?: 'text' | 'password' | 'number' | 'select' | 'checkbox' | 'lines' | 'datetime-local'
  options?: { value: string; label: string }[]
  placeholder?: string
  required?: boolean
}
export type Values = Record<string, any>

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
      <form onSubmit={submit} className="space-y-3">
        {fields.map((f) => (
          <label key={f.name} className="block">
            <span className="mb-1 block text-xs text-muted">{f.label}</span>
            {f.type === 'select' ? (
              <select className="input" value={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.value })}>
                {f.options?.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
              </select>
            ) : f.type === 'checkbox' ? (
              <input type="checkbox" checked={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.checked })} />
            ) : f.type === 'lines' ? (
              <textarea className="input font-mono" rows={5} placeholder={f.placeholder} value={v[f.name]}
                onChange={(e) => setV({ ...v, [f.name]: e.target.value })} />
            ) : (
              <input className="input" type={f.type ?? 'text'} required={f.required} placeholder={f.placeholder}
                autoComplete={f.type === 'password' ? 'new-password' : 'off'} value={v[f.name]}
                onChange={(e) => setV({ ...v, [f.name]: e.target.value })} />
            )}
          </label>
        ))}
        {error && <p className="text-red-400">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>Batal</button>
          <button className="btn btn-primary" disabled={busy}>Simpan</button>
        </div>
      </form>
    </Modal>
  )
}

export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return (
    <div className="fixed inset-0 z-10 flex items-center justify-center bg-bg/80 p-4" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-label={title} className="card max-h-full w-full max-w-lg overflow-y-auto">
        <h2 className="mb-3 font-medium">{title}</h2>
        {children}
      </div>
    </div>
  )
}

export function Confirm({ label = 'Hapus', what, onYes }: { label?: string; what: string; onYes: () => void }) {
  return <button className="btn btn-danger" onClick={() => window.confirm(`${label} ${what}?`) && onYes()}>{label}</button>
}

export const num = (n: number) => new Intl.NumberFormat('id-ID').format(Math.round(n))
export const money = (micros: number) => '$' + (micros / 1e6).toFixed(4)
export const when = (s: string) => (!s || s.startsWith('0001') ? '—' : new Date(s.includes('T') ? s : s.replace(' ', 'T') + 'Z').toLocaleString('id-ID'))

export function Bars({ data, label }: { data: { x: string; y: number }[]; label: string }) {
  const max = Math.max(1, ...data.map((d) => d.y))
  return (
    <figure>
      <figcaption className="mb-1 text-xs text-muted">{label} (maks {num(max)})</figcaption>
      <div className="flex h-28 items-end gap-px">
        {data.map((d) => (
          <div key={d.x} title={`${d.x}: ${num(d.y)}`} className="min-w-1 flex-1 rounded-t bg-signal"
            style={{ height: `${(d.y / max) * 100}%` }} />
        ))}
      </div>
    </figure>
  )
}
