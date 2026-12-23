import { useState } from 'react'
import { api, useAction, useGet, type ApiKey, type Price, type Provider, type UsageEvent, type UsageTotals } from '../api'
import { useUser } from '../main'
import { Bars, compact, FormModal, Menu, Modal, Section, Segment, Table, When, money, num, type Point } from '../ui'

const ranges = [['24h', '24 jam'], ['7d', '7 hari'], ['30d', '30 hari'], ['90d', '90 hari'], ['365d', '1 tahun']] as const
type Range = (typeof ranges)[number][0]

const tokensIn = (t: UsageTotals) => t.in_tokens + t.cache_read_tokens + t.cache_write_tokens
const metrics = {
  requests: { label: 'Request', of: (t: UsageTotals) => t.requests, format: num },
  tokens: { label: 'Token', of: (t: UsageTotals) => tokensIn(t) + t.out_tokens, format: compact },
  cost: { label: 'Biaya', of: (t: UsageTotals) => t.cost_micros, format: money },
  errors: { label: 'Error', of: (t: UsageTotals) => t.errors, format: num },
  latency: { label: 'Latensi rata-rata', of: (t: UsageTotals) => t.avg_latency_ms, format: (n: number) => `${num(n)} ms` },
}
type Metric = keyof typeof metrics

/** The API leaves out buckets without traffic; put them back so gaps show as gaps. Buckets are UTC. */
function timeline(rows: UsageTotals[], range: Range, of: (t: UsageTotals) => number, split: boolean): Point[] {
  const hourly = range === '24h'
  const step = hourly ? 3_600_000 : 86_400_000
  const by = new Map(rows.map((r) => [r.group, r]))
  return Array.from({ length: hourly ? 25 : parseInt(range) + 1 }, (_, i, n = hourly ? 24 : parseInt(range)) => {
    const d = new Date(Date.now() - (n - i) * step)
    const row = by.get(d.toISOString().slice(0, hourly ? 13 : 10).replace('T', ' '))
    return {
      value: row ? of(row) : 0,
      bad: split ? row?.errors : undefined,
      label: hourly
        ? new Date(Math.floor(d.getTime() / step) * step).toLocaleString('id-ID', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
        : d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: range === '365d' ? 'numeric' : undefined, timeZone: 'UTC' }),
    }
  })
}

export function Usage() {
  const admin = useUser().role === 'admin'
  const [f, setF] = useState({ range: '24h' as Range, key_id: '', model: '', provider_id: '' })
  const [metric, setMetric] = useState<Metric>('requests')
  const [offset, setOffset] = useState(0)
  const [detail, setDetail] = useState<number | null>(null)
  const q = new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString()
  const summary = useGet<UsageTotals>(`/usage/summary?${q}`, 15_000, true)
  const chart = useGet<UsageTotals[]>(`/usage/chart?${q}`, 30_000)
  const byModel = useGet<UsageTotals[]>(`/usage/by-model?${q}`, 30_000, true)
  const byKey = useGet<UsageTotals[]>(`/usage/by-key?${q}`, 30_000, true)
  const history = useGet<UsageEvent[]>(`/usage/history?${q}&limit=50&offset=${offset}`, 15_000, true)
  const keys = useGet<ApiKey[]>('/keys')
  const providers = useGet<Provider[]>(admin ? '/providers' : '/keys')
  const keyName = (id: string) => keys.data?.find((k) => k.id === Number(id))?.name ?? `key #${id}`
  const set = (k: keyof typeof f, v: string) => { setF({ ...f, [k]: v }); setOffset(0) }
  const m = metrics[metric]

  return (
    <div className="space-y-16">
      <section aria-label="Lalu lintas">
        <h1 className="mb-6 text-4xl">Usage</h1>
        <div className="mb-8 flex flex-wrap items-center justify-between gap-x-10 gap-y-3">
          <Segment label="Rentang waktu" options={ranges} value={f.range} onChange={(v) => set('range', v)} />
          <div className="flex flex-wrap gap-2">
            <select className="input !w-auto" aria-label="Key" value={f.key_id} onChange={(e) => set('key_id', e.target.value)}>
              <option value="">Semua key</option>
              {keys.data?.map((k) => <option key={k.id} value={k.id}>{k.name}</option>)}
            </select>
            {admin && <select className="input !w-auto" aria-label="Provider" value={f.provider_id} onChange={(e) => set('provider_id', e.target.value)}>
              <option value="">Semua provider</option>
              {(providers.data as Provider[] | undefined)?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>}
            <input className="input !w-56" aria-label="Model" list="usage-models" placeholder="Nama model lengkap" value={f.model} onChange={(e) => set('model', e.target.value)} />
            <datalist id="usage-models">{byModel.data?.map((r) => <option key={r.group} value={r.group} />)}</datalist>
          </div>
        </div>
        <div className="mb-10 flex flex-wrap items-end justify-between gap-x-12 gap-y-6">
          <p aria-live="polite">
            <span className="block text-7xl leading-none font-bold tracking-tighter tabular-nums md:text-9xl">{summary.data ? m.format(m.of(summary.data)) : '…'}</span>
            <span className="mt-2 block text-xl">{m.label.toLowerCase()} dalam {ranges.find(([r]) => r === f.range)![1]}</span>
          </p>
          <div className="flex flex-wrap gap-x-6 gap-y-3" role="group" aria-label="Tampilkan ukuran lain">
            {(Object.keys(metrics) as Metric[]).filter((k) => k !== metric).map((k) => {
              const v = summary.data ? metrics[k].of(summary.data) : null
              return (
                <button key={k} type="button" onClick={() => setMetric(k)} className="group cursor-pointer rounded-md border border-line/70 px-3.5 py-2 text-left transition-colors hover:border-bronze/50 hover:bg-surface">
                  <span className={`block text-2xl font-bold tracking-tight tabular-nums ${k === 'errors' && v ? 'text-danger' : ''}`}>{v === null ? '…' : metrics[k].format(v)}</span>
                  <span className="mt-0.5 block text-muted group-hover:text-bronze">{metrics[k].label}</span>
                </button>
              )
            })}
          </div>
        </div>
        {chart.data ? <Bars data={timeline(chart.data, f.range, m.of, metric === 'requests')} format={m.format} /> : <p className="grid h-80 place-items-center text-muted">Memuat…</p>}
      </section>

      <div className="grid gap-x-16 gap-y-14 xl:grid-cols-2">
        <Breakdown title="Per model" data={byModel.data} metric={metric} name={(g) => g} />
        <Breakdown title="Per key" data={byKey.data} metric={metric} name={keyName} />
      </div>

      <Section title="Riwayat request" note="Pilih baris untuk melihat isi request dan response.">
        <Table onRow={(i) => setDetail(history.data![i].id)}
          empty={offset ? 'Tidak ada request yang lebih lama.' : 'Belum ada request di rentang ini.'}
          head={['Waktu', 'Model', { label: 'Format', minor: true }, 'Status', { label: 'Latensi', num: true }, { label: 'TTFB', num: true, minor: true }, { label: 'Masuk', num: true, minor: true }, { label: 'Keluar', num: true, minor: true }, { label: 'Biaya', num: true }]}
          rows={history.data?.map((e) => [<When at={e.ts} />, e.model, <span className="text-muted">{e.client_format}</span>,
            <span className={e.status >= 400 ? 'font-medium text-danger' : ''} title={e.error_text}>{e.status}</span>,
            `${num(e.latency_ms)} ms`, `${num(e.ttfb_ms)} ms`, num(e.in_tokens), num(e.out_tokens), money(e.cost_micros)])} />
        {(offset > 0 || (history.data?.length ?? 0) >= 50) && (
          <div className="mt-4 flex justify-end gap-2">
            <button className="btn" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>Lebih baru</button>
            <button className="btn" disabled={(history.data?.length ?? 0) < 50} onClick={() => setOffset(offset + 50)}>Lebih lama</button>
          </div>
        )}
      </Section>
      {admin && <Pricing />}
      {detail !== null && <Detail id={detail} onClose={() => setDetail(null)} />}
    </div>
  )
}

/** Sorted by the chosen metric; each row is filled to its size against the largest. */
function Breakdown({ title, data, metric, name }: { title: string; data?: UsageTotals[]; metric: Metric; name: (g: string) => string }) {
  const { of, format } = metrics[metric]
  const rows = data && [...data].sort((a, b) => of(b) - of(a))
  const max = Math.max(1, ...(rows ?? []).map(of))
  return (
    <Section title={title}>
      {!rows ? <p className="text-muted">Memuat…</p> : rows.length === 0 ? <p className="text-muted">Tidak ada lalu lintas.</p> : (
        <ol className="space-y-1.5">
          {rows.map((r) => (
            <li key={r.group} className="relative flex min-h-14 items-center justify-between gap-4 px-3 py-2">
              <span className={`absolute inset-y-0 left-0 ${metric === 'errors' ? 'bg-danger/25' : 'bg-signal/20'}`} style={{ width: `${(of(r) / max) * 100}%` }} />
              <span className="relative min-w-0">
                <span className="block font-medium break-words">{name(r.group)}</span>
                <span className="block text-cream/70">{metric !== 'requests' && `${num(r.requests)} request, `}{compact(tokensIn(r))} token masuk, {compact(r.out_tokens)} keluar, {money(r.cost_micros)}</span>
              </span>
              <span className="relative text-xl font-bold whitespace-nowrap tabular-nums">{format(of(r))}</span>
            </li>
          ))}
        </ol>
      )}
    </Section>
  )
}

function Detail({ id, onClose }: { id: number; onClose: () => void }) {
  const d = useGet<{ event: UsageEvent; request_body: string; response_body: string }>(`/usage/detail/${id}`)
  const pre = 'code max-h-60 whitespace-pre-wrap break-all'
  return (
    <Modal light title={`Request #${id}`} onClose={onClose}>
      {!d.data ? <p className={d.error ? 'text-danger' : 'text-muted'}>{d.error?.message ?? 'Memuat…'}</p> : <div className="space-y-4">
        <p className="break-words">{d.data.event.model} lewat <code>{d.data.event.endpoint}</code>, status <span className={d.data.event.status >= 400 ? 'text-danger' : ''}>{d.data.event.status}</span></p>
        {d.data.event.error_text && <p className="break-words text-danger">{d.data.event.error_text}</p>}
        {d.data.request_body || d.data.response_body ? <>
          <div><h3 className="mb-1.5 font-medium">Request</h3><pre className={pre}>{d.data.request_body || 'kosong'}</pre></div>
          <div><h3 className="mb-1.5 font-medium">Response</h3><pre className={pre}>{d.data.response_body || 'kosong'}</pre></div>
        </> : <p className="text-muted">Isi request dan response tidak disimpan. Aktifkan penyimpanan di pengaturan key.</p>}
      </div>}
      <div className="mt-5 flex justify-end"><button className="btn" onClick={onClose}>Tutup</button></div>
    </Modal>
  )
}

function Pricing() {
  const prices = useGet<Price[]>('/pricing')
  const settings = useGet<{ retention: { detail_days: number; event_days: number } }>('/settings')
  const [add, setAdd] = useState<'price' | 'retention' | null>(null)
  const del = useAction((m: string) => api('DELETE', `/pricing/${m.split('/').map(encodeURIComponent).join('/')}`))
  const usd = (v: number) => (v / 1e6).toString()
  return (
    <Section title="Harga model" note="USD per 1 juta token. Dipakai untuk menghitung biaya."
      actions={<button className="btn" onClick={() => setAdd('price')}>Atur harga</button>}>
      <Table empty="Belum ada harga, jadi semua biaya dihitung nol."
        head={['Model', ...['Input', 'Output', 'Cache read', 'Cache write'].map((label) => ({ label, num: true })), { label: 'Tindakan', act: true }]}
        rows={prices.data?.map((p) => [p.model, usd(p.in_per_mtok_micros), usd(p.out_per_mtok_micros), usd(p.cache_read_per_mtok_micros), usd(p.cache_write_per_mtok_micros),
          <Menu label={p.model} items={[{ label: 'Hapus', confirm: `Hapus harga ${p.model}?`, run: () => del.mutate(p.model) }]} />])} />
      {settings.data && <p className="mt-6">
        Isi request disimpan {settings.data.retention.detail_days} hari, riwayat {settings.data.retention.event_days} hari.{' '}
        <button className="link" onClick={() => setAdd('retention')}>Ubah masa simpan</button>
      </p>}
      {add === 'price' && <FormModal title="Harga" fields={[
        { name: 'model', label: 'Model', hint: 'prefix/model atau nama modelnya saja.', required: true },
        ...[['in', 'Input'], ['out', 'Output'], ['cache_read', 'Cache read'], ['cache_write', 'Cache write']].map(([name, label]) => ({ name, label: `${label}, USD per 1 juta token`, placeholder: '0' })),
      ]} onSubmit={async (v) => {
        const micros = (x: string) => Math.round(Number(x || 0) * 1e6)
        await api('POST', '/pricing', { model: v.model, in_per_mtok_micros: micros(v.in), out_per_mtok_micros: micros(v.out), cache_read_per_mtok_micros: micros(v.cache_read), cache_write_per_mtok_micros: micros(v.cache_write) })
        await prices.refetch()
      }} onClose={() => setAdd(null)} />}
      {add === 'retention' && <FormModal title="Masa simpan" initial={settings.data?.retention} fields={[
        { name: 'detail_days', label: 'Isi request/response (hari)', type: 'number', required: true },
        { name: 'event_days', label: 'Riwayat request (hari)', type: 'number', required: true },
      ]} onSubmit={async (v) => { await api('PUT', '/settings', { retention: v }); await settings.refetch() }} onClose={() => setAdd(null)} />}
    </Section>
  )
}
