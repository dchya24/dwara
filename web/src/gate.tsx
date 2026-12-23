import { useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { isReady, useGet, type ApiKey, type Connection, type Provider, type UsageTotals } from './api'
import { num } from './ui'

type Tokens = { input: number; output: number; read: number; write: number }
const none: Tokens = { input: 0, output: 0, read: 0, write: 0 }
const tokens = (r: UsageTotals): Tokens => ({ input: r.in_tokens, output: r.out_tokens, read: r.cache_read_tokens, write: r.cache_write_tokens })
const add = (a: Tokens, b: Tokens): Tokens => ({ input: a.input + b.input, output: a.output + b.output, read: a.read + b.read, write: a.write + b.write })

type Lane = { id: string; name: string; n: number; tok: Tokens; live?: boolean; bad?: boolean }
type Side = 'in' | 'out'

/** The busiest lanes, the rest folded into one so every request is still drawn. */
function fold(all: Lane[], cap: number): Lane[] {
  const sorted = [...all].sort((a, b) => b.n - a.n)
  if (sorted.length <= cap) return sorted
  const rest = sorted.slice(cap - 1)
  return [...sorted.slice(0, cap - 1), {
    id: 'rest', name: `${rest.length} lainnya`, n: rest.reduce((t, l) => t + l.n, 0), tok: rest.reduce((t, l) => add(t, l.tok), none),
  }]
}

/** Busiest lane in the middle, so the widest stream runs straightest. */
const centred = (ls: Lane[]) => [...ls].sort((a, b) => b.n - a.n).reduce<Lane[]>((out, l, i) => (i % 2 ? [...out, l] : [l, ...out]), [])

// Traces are raised: a blurred shadow, a darker wall one step below, then the lit top. Colours follow the theme.
const mix = (c: string, pct: number, into: string) => `color-mix(in srgb, ${c} ${pct}%, ${into})`
const TOP = { live: 'var(--color-signal)', idle: mix('var(--color-cream)', 26, 'var(--color-bg)'), hot: mix('var(--color-cream)', 55, 'var(--color-bg)') }
const WALL = { live: mix('var(--color-signal)', 55, '#000'), idle: mix('var(--color-cream)', 12, 'var(--color-bg)'), hot: mix('var(--color-cream)', 28, 'var(--color-bg)') }

function Trace({ d, x, y, live, hot, hit }: { d: string; x: number; y: number; live: boolean; hot: boolean; hit: object }) {
  const k = live ? 'live' : hot ? 'hot' : 'idle'
  return (
    <g {...hit} className="cursor-default">
      <path d={d} stroke="#000" strokeOpacity=".4" strokeWidth="4" transform="translate(0 8)" filter="url(#gate-blur)" />
      <path d={d} style={{ stroke: WALL[k] }} strokeWidth="3.5" transform="translate(0 4)" />
      <path d={d} style={{ stroke: TOP[k] }} strokeWidth="3.5" />
      <path d={d} stroke="#fff" strokeOpacity={live ? .35 : .1} transform="translate(0 -1)" />
      {/* Pad: a short cylinder, ringed in bronze while it is being read. */}
      <ellipse cx={x} cy={y + 7} rx="8" ry="4.5" fill="#000" opacity=".4" filter="url(#gate-blur)" />
      <rect x={x - 5.5} y={y} width="11" height="4" style={{ fill: WALL[k] }} />
      <ellipse cx={x} cy={y + 4} rx="5.5" ry="3.5" style={{ fill: WALL[k] }} />
      <ellipse cx={x} cy={y} rx="5.5" ry="3.5" style={{ fill: TOP[k], stroke: hot ? 'var(--color-bronze)' : 'none' }} strokeWidth="1.5" />
      <ellipse cx={x} cy={y} rx="2.5" ry="1.5" fill="var(--color-bg)" opacity={live ? .3 : .6} />
      <path d={d} stroke="transparent" strokeWidth="16" pointerEvents="stroke" />
    </g>
  )
}

/** The last 24 hours as one board: keys come in on top, pass the chip, and leave to providers. Failures stop inside. */
export function Gate({ keys, admin }: { keys?: ApiKey[]; admin: boolean }) {
  const byKey = useGet<UsageTotals[]>('/usage/by-key?range=24h', 15_000)
  const byModel = useGet<UsageTotals[]>('/usage/by-model?range=24h', 15_000)
  const providers = useGet<Provider[]>(admin ? '/providers' : '/keys')
  const conns = useGet<Connection[]>(admin ? '/connections' : '/keys', admin ? 30_000 : undefined)
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  const [tip, setTip] = useState<{ side: Side; id: string } | null>(null)
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])

  const phone = w < 640
  const cap = phone ? 3 : 6
  const used = new Map(byKey.data?.map((r) => [Number(r.group), r]))
  const known = new Set(keys?.map((k) => k.id))
  const entering = centred(fold([
    ...(keys ?? []).map((k) => ({ id: String(k.id), name: k.name, n: used.get(k.id)?.requests ?? 0, tok: used.has(k.id) ? tokens(used.get(k.id)!) : none })),
    ...[...used].filter(([id]) => !known.has(id)).map(([id, r]) => ({ id: `gone-${id}`, name: `key #${id}`, n: r.requests, tok: tokens(r) })),
  ], cap))

  // Only a request that was answered carries its provider's prefix, so count successes per prefix.
  const passed = new Map<string, number>()
  const spent = new Map<string, Tokens>()
  for (const r of byModel.data ?? []) {
    const prefix = r.group.split('/')[0]
    const ok = r.requests - r.errors
    if (ok > 0) passed.set(prefix, (passed.get(prefix) ?? 0) + ok)
    spent.set(prefix, add(spent.get(prefix) ?? none, tokens(r)))
  }
  const list = admin ? (providers.data as Provider[] | undefined) ?? [] : []
  const names = new Set(list.map((p) => p.prefix))
  const leaving = centred(fold([
    ...list.filter((p) => p.is_active || passed.has(p.prefix)).map((p) => {
      const mine = (conns.data as Connection[] | undefined)?.filter((c) => c.provider_id === p.id && c.is_active) ?? []
      const live = p.is_active && mine.some(isReady)
      return { id: p.prefix, name: p.name, n: passed.get(p.prefix) ?? 0, tok: spent.get(p.prefix) ?? none, live, bad: !!conns.data && !live }
    }),
    ...[...passed].filter(([k]) => !names.has(k)).map(([k, n]) => ({ id: k, name: k, n, tok: spent.get(k) ?? none })),
  ], cap))

  const total = entering.reduce((t, l) => t + l.n, 0)
  const out = leaving.reduce((t, l) => t + l.n, 0)
  const failed = Math.max(0, total - out)

  // The chip is wide enough to hold both counts either side of the pins.
  const sp = phone ? 14 : 20
  const chipW = Math.min(w - 24, phone ? 300 : 520)
  const chipH = phone ? 80 : 108
  const top = entering.length ? (phone ? 64 : 84) : (phone ? 16 : 24)
  const bottom = leaving.length ? (phone ? 64 : 84) : (phone ? 20 : 28)
  const h = top + chipH + bottom
  const mid = w / 2
  const pad = 10

  /** Nested traces: the outer lane turns nearest the chip, so no two ever cross. */
  const route = (ls: Lane[], side: Side) => ls.map((l, i) => {
    const x = (w / ls.length) * (i + .5)
    const pin = mid + (i - (ls.length - 1) / 2) * sp
    const turn = 16 + Math.min(i, ls.length - 1 - i) * 14
    const d = side === 'in'
      ? `M${x} ${pad}V${top - turn}H${pin}V${top + 2}`
      : `M${x} ${h - pad}V${top + chipH + turn}H${pin}V${top + chipH - 2}`
    return { ...l, side, x, d, y: side === 'in' ? pad : h - pad }
  })
  const traces = [...route(entering, 'in'), ...route(leaving, 'out')]
  const hot = (t: { side: Side; id: string }) => tip?.side === t.side && tip.id === t.id
  // Idle first, so a lit trace is never buried; the one being read last.
  const drawn = [...traces].sort((a, b) => (+hot(a) - +hot(b)) || (+(a.n > 0) - +(b.n > 0)))

  /** Hover for a mouse, tap for touch, focus for the keyboard. */
  const reach = (side: Side, id: string) => ({
    onPointerEnter: (e: PointerEvent) => { if (e.pointerType === 'mouse') setTip({ side, id }) },
    onPointerLeave: (e: PointerEvent) => { if (e.pointerType === 'mouse') setTip(null) },
    onPointerUp: (e: PointerEvent) => { if (e.pointerType !== 'mouse') setTip((t) => (t?.side === side && t.id === id ? null : { side, id })) },
  })

  const Labels = ({ ls, side }: { ls: Lane[]; side: Side }) => (
    <ul className="grid text-center" style={{ gridTemplateColumns: `repeat(${ls.length || 1}, minmax(0, 1fr))` }}>
      {ls.map((l) => (
        <li key={l.id} tabIndex={0} {...reach(side, l.id)} onFocus={() => setTip({ side, id: l.id })} onBlur={() => setTip(null)}
          className={`flex cursor-default flex-col rounded-md px-1 ${side === 'out' ? 'pt-2' : 'justify-end pb-2'}`}>
          <span className="truncate font-medium" title={l.name}>{l.name}</span>
          <span className={l.bad ? 'text-danger' : 'text-muted'}>{l.n ? num(l.n) : l.bad ? '' : 'sepi'}{l.bad && (l.n ? ', tidak siap' : 'tidak siap')}</span>
        </li>
      ))}
    </ul>
  )

  const shown = tip ? traces.find((t) => t.side === tip.side && t.id === tip.id) : undefined
  const tipW = Math.min(224, w - 16)
  const idle = shown && !shown.n && !shown.tok.input && !shown.tok.output && !shown.tok.read && !shown.tok.write

  return (
    <section aria-label="Lalu lintas 24 jam terakhir" ref={box}>
      <Labels ls={entering} side="in" />
      <div className="relative" style={{ height: h }}>
        {w > 0 && (
          <svg width={w} height={h} className="absolute inset-0" fill="none" strokeLinejoin="round" aria-hidden="true">
            <defs>
              <filter id="gate-blur" x="-20%" y="-20%" width="140%" height="140%"><feGaussianBlur stdDeviation="3" /></filter>
              <linearGradient id="gate-chip" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style={{ stopColor: mix('var(--color-cream)', 8, 'var(--color-surface)') }} />
                <stop offset="1" stopColor="var(--color-surface)" />
              </linearGradient>
            </defs>
            {drawn.map((t) => <Trace key={`${t.side}-${t.id}`} d={t.d} x={t.x} y={t.y} live={t.n > 0} hot={hot(t)} hit={reach(t.side, t.id)} />)}
            {/* The chip: a block with a bronze rim, standing on its own wall. */}
            <rect x={mid - chipW / 2} y={top + 12} width={chipW} height={chipH} rx="4" fill="#000" opacity=".4" filter="url(#gate-blur)" />
            <rect x={mid - chipW / 2} y={top + 8} width={chipW} height={chipH} rx="4" style={{ fill: mix('var(--color-bronze)', 55, '#000') }} />
            <rect x={mid - chipW / 2} y={top} width={chipW} height={chipH} rx="4" fill="url(#gate-chip)" stroke="var(--color-bronze)" strokeWidth="2" />
            <circle cx={mid - chipW / 2 + 10} cy={top + 10} r="2" fill="var(--color-bronze)" />
            {!phone && <text x={mid} y={top + chipH / 2 + 4} textAnchor="middle" fill="var(--color-muted)" fontSize="11" fontWeight="600" letterSpacing="3">DWARA</text>}
          </svg>
        )}
        {/* The counts sit inside the chip, either side of the pins. */}
        <p className="absolute text-right" style={{ right: mid + (phone ? 28 : 80), top: top + chipH / 2 - (phone ? 26 : 42) }}>
          <span className="block text-3xl leading-none font-bold tracking-tight tabular-nums md:text-6xl">{num(total)}</span>
          <span className="mt-1.5 block">{phone ? 'masuk, 24 jam' : 'request masuk, 24 jam'}</span>
        </p>
        <p className="absolute" style={{ left: mid + (phone ? 28 : 80), top: top + chipH / 2 - (phone ? 26 : 42) }}>
          <span className={`block text-3xl leading-none font-bold tracking-tight tabular-nums md:text-6xl ${failed ? 'text-danger' : ''}`}>{num(failed)}</span>
          <span className="mt-1.5 block">{phone ? 'gagal' : 'gagal, tidak sampai'}</span>
        </p>
        {shown && (
          <dl role="tooltip" className="pointer-events-none absolute z-10 grid grid-cols-[1fr_auto] gap-x-4 gap-y-1 rounded-md border border-cream/15 bg-surface p-3 text-left shadow-lg"
            style={{ width: tipW, left: Math.min(Math.max(shown.x - tipW / 2, 8), w - tipW - 8), ...(shown.side === 'in' ? { top: pad + 18 } : { bottom: pad + 18 }) }}>
            <dt className="col-span-2 truncate font-medium">{shown.name}</dt>
            <dd className="col-span-2 mb-1 text-muted">
              {idle ? 'Tidak ada pemakaian, 24 jam terakhir.' : `${num(shown.n)} ${shown.side === 'in' ? 'request' : 'berhasil'}, 24 jam terakhir`}
              {shown.bad && <span className="text-danger">{idle ? ' ' : ', '}koneksi tidak siap</span>}
            </dd>
            {!idle && ([['Input', shown.tok.input], ['Output', shown.tok.output], ['Cache dibaca', shown.tok.read], ['Cache ditulis', shown.tok.write]] as const).map(([k, v]) => (
              <div key={k} className="col-span-2 grid grid-cols-subgrid">
                <dt className="text-muted">{k}</dt>
                <dd className="tabular-nums">{num(v)}</dd>
              </div>
            ))}
          </dl>
        )}
      </div>
      {leaving.length > 0 ? <Labels ls={leaving} side="out" />
        : <p className="pt-2 text-center text-muted">{admin ? <>Belum ada tujuan. <Link to="/providers" className="link">Tambah provider</Link></> : 'Belum ada request yang lewat.'}</p>}
    </section>
  )
}
