import { useState } from 'react'
import { api, useAction, useGet, type ApiKey, type Price, type Provider, type UsageEvent, type UsageTotals } from '../api'
import { useUser } from '../main'
import { Bars, Card, Confirm, FormModal, Modal, Page, Table, money, num, when } from '../ui'

export function Usage() {
  const admin = useUser().role === 'admin'
  const [f, setF] = useState({ range: '24h', key_id: '', model: '', provider_id: '' })
  const [offset, setOffset] = useState(0)
  const [detail, setDetail] = useState<number | null>(null)
  const q = new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString()
  const summary = useGet<UsageTotals>(`/usage/summary?${q}`, 15_000)
  const chart = useGet<UsageTotals[]>(`/usage/chart?${q}`, 30_000)
  const byModel = useGet<UsageTotals[]>(`/usage/by-model?${q}`, 30_000)
  const byKey = useGet<UsageTotals[]>(`/usage/by-key?${q}`, 30_000)
  const history = useGet<UsageEvent[]>(`/usage/history?${q}&limit=50&offset=${offset}`, 15_000)
  const keys = useGet<ApiKey[]>('/keys')
  const providers = useGet<Provider[]>(admin ? '/providers' : '/keys')
  const keyName = (id: string) => keys.data?.find((k) => k.id === Number(id))?.name ?? `#${id}`
  const set = (k: keyof typeof f, v: string) => { setF({ ...f, [k]: v }); setOffset(0) }
  const s = summary.data
  const series = chart.data ?? []

  return (
    <Page title="Usage" actions={<>
      <select className="input w-auto" value={f.range} onChange={(e) => set('range', e.target.value)}>
        {['24h', '7d', '30d', '90d', '365d'].map((r) => <option key={r}>{r}</option>)}
      </select>
      <select className="input w-auto" value={f.key_id} onChange={(e) => set('key_id', e.target.value)}>
        <option value="">semua key</option>
        {keys.data?.map((k) => <option key={k.id} value={k.id}>{k.name}</option>)}
      </select>
      {admin && <select className="input w-auto" value={f.provider_id} onChange={(e) => set('provider_id', e.target.value)}>
        <option value="">semua provider</option>
        {(providers.data as Provider[] | undefined)?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select>}
      <input className="input w-40" placeholder="filter model" value={f.model} onChange={(e) => set('model', e.target.value)} />
    </>}>
      <div className="grid grid-cols-2 gap-2 md:grid-cols-5">
        {[['Request', num(s?.requests ?? 0)], ['Error', num(s?.errors ?? 0)], ['Token masuk', num((s?.in_tokens ?? 0) + (s?.cache_read_tokens ?? 0) + (s?.cache_write_tokens ?? 0))], ['Token keluar', num(s?.out_tokens ?? 0)], ['Biaya', money(s?.cost_micros ?? 0)]].map(([k, v]) => (
          <div key={k} className="card"><p className="text-xs text-zinc-500">{k}</p><p className="text-xl font-semibold">{v}</p></div>
        ))}
      </div>
      <div className="grid gap-2 md:grid-cols-3">
        <div className="card"><Bars label="Token" data={series.map((r) => ({ x: r.group, y: r.in_tokens + r.out_tokens }))} /></div>
        <div className="card"><Bars label="Biaya (µ$)" data={series.map((r) => ({ x: r.group, y: r.cost_micros }))} /></div>
        <div className="card"><Bars label="Latensi rata-rata (ms)" data={series.map((r) => ({ x: r.group, y: r.avg_latency_ms }))} /></div>
      </div>
      <div className="grid gap-2 md:grid-cols-2">
        {([['Per model', byModel.data, (g: string) => g], ['Per key', byKey.data, keyName]] as const).map(([title, data, name]) => (
          <Card key={title} title={title}>
            <Table head={['', 'Request', 'Masuk', 'Keluar', 'Biaya']}
              rows={(data ?? []).map((r) => [name(r.group), num(r.requests), num(r.in_tokens), num(r.out_tokens), money(r.cost_micros)])} />
          </Card>
        ))}
      </div>
      <Card title="Riwayat">
        <Table head={['Waktu', 'Model', 'Format', 'Status', 'Latensi', 'TTFB', 'Token', 'Biaya', '']}
          rows={(history.data ?? []).map((e) => [when(e.ts), e.model, e.client_format,
            <span className={e.status >= 400 ? 'text-red-600' : ''} title={e.error_text}>{e.status}</span>,
            `${num(e.latency_ms)} ms`, `${num(e.ttfb_ms)} ms`, `${num(e.in_tokens)} / ${num(e.out_tokens)}`, money(e.cost_micros),
            <button className="btn py-0" onClick={() => setDetail(e.id)}>Detail</button>])} />
        <div className="mt-2 flex justify-end gap-1">
          <button className="btn" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>Sebelumnya</button>
          <button className="btn" disabled={(history.data?.length ?? 0) < 50} onClick={() => setOffset(offset + 50)}>Berikutnya</button>
        </div>
      </Card>
      {admin && <Pricing />}
      {detail !== null && <Detail id={detail} onClose={() => setDetail(null)} />}
    </Page>
  )
}

function Detail({ id, onClose }: { id: number; onClose: () => void }) {
  const d = useGet<{ event: UsageEvent; request_body: string; response_body: string }>(`/usage/detail/${id}`)
  const pre = 'max-h-60 overflow-auto whitespace-pre-wrap break-all rounded bg-zinc-100 p-2 text-xs dark:bg-zinc-800'
  return (
    <Modal title={`Request #${id}`} onClose={onClose}>
      {d.data && <div className="space-y-2">
        <p>{d.data.event.model} · {d.data.event.endpoint} · {d.data.event.status}</p>
        {d.data.event.error_text && <p className="text-red-600">{d.data.event.error_text}</p>}
        <p className="text-xs text-zinc-500">Request</p><pre className={pre}>{d.data.request_body || 'tidak disimpan'}</pre>
        <p className="text-xs text-zinc-500">Response</p><pre className={pre}>{d.data.response_body || 'tidak disimpan'}</pre>
      </div>}
      <div className="mt-3 flex justify-end"><button className="btn" onClick={onClose}>Tutup</button></div>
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
    <Card title="Harga (USD per 1 juta token) & retensi">
      <div className="mb-2 flex gap-2">
        <button className="btn" onClick={() => setAdd('price')}>Atur harga</button>
        <button className="btn" onClick={() => setAdd('retention')}>
          Retensi: detail {settings.data?.retention.detail_days} hari, event {settings.data?.retention.event_days} hari
        </button>
      </div>
      <Table head={['Model', 'Input', 'Output', 'Cache read', 'Cache write', '']}
        rows={(prices.data ?? []).map((p) => [p.model, usd(p.in_per_mtok_micros), usd(p.out_per_mtok_micros), usd(p.cache_read_per_mtok_micros), usd(p.cache_write_per_mtok_micros),
          <Confirm what={p.model} onYes={() => del.mutate(p.model)} />])} />
      {add === 'price' && <FormModal title="Harga" fields={[
        { name: 'model', label: 'Model (prefix/model atau nama model)', required: true },
        ...['in', 'out', 'cache_read', 'cache_write'].map((n) => ({ name: n, label: `${n} (USD / 1M)`, placeholder: '0' })),
      ]} onSubmit={async (v) => {
        const micros = (x: string) => Math.round(Number(x || 0) * 1e6)
        await api('POST', '/pricing', { model: v.model, in_per_mtok_micros: micros(v.in), out_per_mtok_micros: micros(v.out), cache_read_per_mtok_micros: micros(v.cache_read), cache_write_per_mtok_micros: micros(v.cache_write) })
        await prices.refetch()
      }} onClose={() => setAdd(null)} />}
      {add === 'retention' && <FormModal title="Retensi" initial={settings.data?.retention} fields={[
        { name: 'detail_days', label: 'Isi request/response (hari)', type: 'number', required: true },
        { name: 'event_days', label: 'Riwayat request (hari)', type: 'number', required: true },
      ]} onSubmit={async (v) => { await api('PUT', '/settings', { retention: v }); await settings.refetch() }} onClose={() => setAdd(null)} />}
    </Card>
  )
}
