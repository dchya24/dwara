import { useLayoutEffect, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { isReady, useGet, type ApiKey, type Connection, type Provider, type UsageTotals } from './api'
import { num } from './ui'

/** One half of the split gate as [distance from the passage, height], both 0..1: straight inside, stepped outside. */
const steps = [[0, 0], [.14, .05], [.14, .165], [.27, .165], [.27, .27], [.41, .27], [.41, .385], [.54, .385], [.54, .52], [.68, .52], [.68, .675], [.84, .675], [.84, .915], [1, .915], [1, 1], [0, 1]]
const tiers = steps.slice(1, -2).filter(([, y], i, a) => a[i + 1]?.[1] === y)
export function Tower({ x, y, w, h, plain }: { x: number; y: number; w: number; h: number; plain?: boolean }) {
  // A negative width builds the left half; plain leaves one wide course free for lettering.
  return (
    <g stroke="var(--color-bronze)" strokeLinejoin="round">
      <path d={`M${steps.map(([a, b]) => `${x + a * w} ${y + b * h}`).join('L')}Z`} fill="var(--color-surface)" strokeWidth="2" />
      <path d={tiers.filter(([, b]) => !plain || b !== .675).map(([a, b]) => `M${x} ${y + b * h}H${x + a * w}`).join('')} strokeWidth="1" opacity=".55" />
    </g>
  )
}

type Lane = { id: string; name: string; n: number; live?: boolean; bad?: boolean }

/** The busiest lanes, the rest folded into one so every request is still drawn. */
function fold(all: Lane[], cap: number): Lane[] {
  const sorted = [...all].sort((a, b) => b.n - a.n)
  if (sorted.length <= cap) return sorted
  const rest = sorted.slice(cap - 1)
  return [...sorted.slice(0, cap - 1), { id: 'rest', name: `${rest.length} lainnya`, n: rest.reduce((t, l) => t + l.n, 0) }]
}

/** Busiest lane in the middle, so the widest stream runs straightest. */
const centred = (ls: Lane[]) => [...ls].sort((a, b) => b.n - a.n).reduce<Lane[]>((out, l, i) => (i % 2 ? [...out, l] : [l, ...out]), [])

/** The last 24 hours as one stream: keys come in on top, pass the gate, and leave to providers. Failures stop inside. */
export function Gate({ keys, admin }: { keys?: ApiKey[]; admin: boolean }) {
  const byKey = useGet<UsageTotals[]>('/usage/by-key?range=24h', 15_000)
  const byModel = useGet<UsageTotals[]>('/usage/by-model?range=24h', 15_000)
  const providers = useGet<Provider[]>(admin ? '/providers' : '/keys')
  const conns = useGet<Connection[]>(admin ? '/connections' : '/keys', admin ? 30_000 : undefined)
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])

  const phone = w < 640
  const cap = phone ? 3 : 6
  const used = new Map(byKey.data?.map((r) => [Number(r.group), r.requests]))
  const known = new Set(keys?.map((k) => k.id))
  const entering = centred(fold([
    ...(keys ?? []).map((k) => ({ id: String(k.id), name: k.name, n: used.get(k.id) ?? 0 })),
    ...[...used].filter(([id]) => !known.has(id)).map(([id, n]) => ({ id: `gone-${id}`, name: `key #${id}`, n })),
  ], cap))

  // Only a request that was answered carries its provider's prefix, so count successes per prefix.
  const passed = new Map<string, number>()
  for (const r of byModel.data ?? []) {
    const ok = r.requests - r.errors
    if (ok > 0) passed.set(r.group.split('/')[0], (passed.get(r.group.split('/')[0]) ?? 0) + ok)
  }
  const list = admin ? (providers.data as Provider[] | undefined) ?? [] : []
  const names = new Set(list.map((p) => p.prefix))
  const leaving = centred(fold([
    ...list.filter((p) => p.is_active || passed.has(p.prefix)).map((p) => {
      const mine = (conns.data as Connection[] | undefined)?.filter((c) => c.provider_id === p.id && c.is_active) ?? []
      const live = p.is_active && mine.some(isReady)
      return { id: p.prefix, name: p.name, n: passed.get(p.prefix) ?? 0, live, bad: !!conns.data && !live }
    }),
    ...[...passed].filter(([k]) => !names.has(k)).map(([k, n]) => ({ id: k, name: k, n })),
  ], cap))

  const total = entering.reduce((t, l) => t + l.n, 0)
  const out = leaving.reduce((t, l) => t + l.n, 0)
  const failed = Math.max(0, total - out)

  const band = Math.min(w * .13, 120)
  const pass = band + (phone ? 18 : 32)
  const top = entering.length ? (phone ? 100 : 140) : (phone ? 16 : 24)
  const body = phone ? 200 : 250
  const bottom = leaving.length ? (phone ? 90 : 140) : (phone ? 20 : 28)
  const h = top + body + bottom
  const tw = Math.min((w - pass) / 2 - 1, 440)
  const mid = w / 2

  // Each lane gets a slice of the band; slices sit side by side and read as one stream in the passage.
  const lanes = (ls: Lane[]) => {
    let at = mid - band / 2
    return ls.map((l, i) => {
      const size = total ? (l.n / total) * band : 0
      const x = (w / ls.length) * (i + .5)
      const g = size ? at + size / 2 : mid
      at += size
      return { ...l, size, x, g }
    })
  }
  const turn = top + body / 2
  // Busy lanes are filled ribbons whose two edges bend on their own: a thick stroke on a bend folds over itself.
  // Idle lanes stay hairlines. Smallest first, so a hairline never crosses a stream; wide ones last.
  const bend = (a: number, b: number, from: number, to: number) => `C${a} ${from + (to - from) * .5} ${b} ${from + (to - from) * .5} ${b} ${to}`
  const streams = [
    ...lanes(entering).map((l) => {
      const [a, b, r] = [l.x - l.size / 2, l.g - l.size / 2, l.size]
      return { key: `in-${l.id}`, size: l.size, line: `M${l.x} 0C${l.x} ${top / 2} ${l.g} ${top / 2} ${l.g} ${top}V${turn + 1}`,
        d: `M${a} 0${bend(a, b, 0, top)}V${turn + 1}h${r}V${top}${bend(b + r, a + r, top, 0)}Z` }
    }),
    ...lanes(leaving).map((l) => {
      const [a, b, r, end] = [l.g - l.size / 2, l.x - l.size / 2, l.size, top + body]
      return { key: `out-${l.id}`, size: l.size, line: `M${l.g} ${turn}V${end}C${l.g} ${end + bottom / 2} ${l.x} ${end + bottom / 2} ${l.x} ${h}`,
        d: `M${a} ${turn}V${end}${bend(a, b, end, h)}h${r}${bend(b + r, a + r, h, end)}V${turn}Z` }
    }),
  ].sort((a, b) => a.size - b.size)
  const stub = (failed / (total || 1)) * band

  const Labels = ({ ls, below }: { ls: Lane[]; below?: boolean }) => (
    <ul className="grid text-center" style={{ gridTemplateColumns: `repeat(${ls.length || 1}, minmax(0, 1fr))` }}>
      {ls.map((l) => (
        <li key={l.id} className={`flex flex-col px-1 ${below ? 'pt-2' : 'justify-end pb-2'}`}>
          <span className="truncate font-medium" title={l.name}>{l.name}</span>
          <span className={l.bad ? 'text-danger' : 'text-muted'}>{l.n ? num(l.n) : l.bad ? '' : 'sepi'}{l.bad && (l.n ? ', tidak siap' : 'tidak siap')}</span>
        </li>
      ))}
    </ul>
  )

  return (
    <section aria-label="Lalu lintas 24 jam terakhir" ref={box}>
      <Labels ls={entering} />
      <div className="relative" style={{ height: h }}>
        {w > 0 && (
          <svg width={w} height={h} className="absolute inset-0" fill="none" aria-hidden="true">
            <Tower x={mid - pass / 2} y={top} w={-tw} h={body} plain />
            <Tower x={mid + pass / 2} y={top} w={tw} h={body} plain />
            {streams.map((l) => l.size > 0
              ? <path key={l.key} d={l.d} fill="var(--color-signal)" stroke="var(--color-signal)" strokeWidth=".5" />
              : <path key={l.key} d={l.line} stroke="var(--color-idle)" strokeWidth="1" />)}
            {failed > 0 && <rect x={mid + band / 2 - Math.max(stub, 2)} y={turn} width={Math.max(stub, 2)} height={body * .18} fill="var(--color-danger)" />}
          </svg>
        )}
        {/* The counts are cut into the stone on either side of the passage. */}
        <p className="absolute text-right" style={{ right: mid + pass / 2 + (phone ? 10 : 24), top: turn + body * .06 }}>
          <span className="block text-3xl leading-none font-bold tracking-tight tabular-nums md:text-6xl">{num(total)}</span>
          <span className="mt-1.5 block">{phone ? 'masuk, 24 jam' : 'request masuk, 24 jam'}</span>
        </p>
        <p className="absolute" style={{ left: mid + pass / 2 + (phone ? 10 : 24), top: turn + body * .06 }}>
          <span className={`block text-3xl leading-none font-bold tracking-tight tabular-nums md:text-6xl ${failed ? 'text-danger' : ''}`}>{num(failed)}</span>
          <span className="mt-1.5 block">{phone ? 'gagal' : 'gagal, tidak sampai'}</span>
        </p>
      </div>
      {leaving.length > 0 ? <Labels ls={leaving} below />
        : <p className="pt-2 text-center text-muted">{admin ? <>Belum ada tujuan. <Link to="/providers" className="link">Tambah provider</Link></> : 'Belum ada request yang lewat.'}</p>}
    </section>
  )
}
