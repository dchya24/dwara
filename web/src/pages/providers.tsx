import { useState } from 'react'
import { api, useAction, useGet, type Connection, type Model, type Provider, type TestResult } from '../api'
import { Card, Confirm, FormModal, Modal, Page, Table, when, type Field, type Values, Status } from '../ui'

const providerFields: Field[] = [
  { name: 'kind', label: 'Jenis', type: 'select', options: [{ value: 'openai', label: 'OpenAI-compatible' }, { value: 'anthropic', label: 'Anthropic-compatible' }, { value: 'antigravity', label: 'Antigravity (Google OAuth)' }] },
  { name: 'name', label: 'Nama', required: true },
  { name: 'prefix', label: 'Prefix model (mis. or → or/model)', required: true },
  { name: 'base_url', label: 'Base URL (kosongkan untuk Antigravity)', placeholder: 'https://api.openai.com/v1' },
  { name: 'is_active', label: 'Aktif', type: 'checkbox' },
]

const connFields: Field[] = [
  { name: 'name', label: 'Nama', required: true },
  { name: 'api_key', label: 'API key (kosong = tidak diubah)', type: 'password' },
  { name: 'priority', label: 'Prioritas (kecil = didahulukan)', type: 'number' },
  { name: 'is_active', label: 'Aktif', type: 'checkbox' },
]

export function Providers() {
  const providers = useGet<Provider[]>('/providers')
  const conns = useGet<Connection[]>('/connections', 10_000)
  const models = useGet<Model[]>('/models')
  const [editP, setEditP] = useState<Provider | 'new' | null>(null)
  const [editC, setEditC] = useState<{ provider: number; conn?: Connection } | null>(null)
  const [addModel, setAddModel] = useState<number | null>(null)
  const [oauth, setOauth] = useState<number | null>(null)
  const del = useAction((path: string) => api('DELETE', path))
  const post = useAction((path: string) => api('POST', path, {}))
  const test = useAction((path: string) => api<TestResult>('POST', path, {}), (r) => alert(r.ok ? 'Koneksi OK' : `Gagal: ${r.error}`))
  const sync = useAction((id: number) => api<{ synced: number }>('POST', `/providers/${id}/sync-models`, {}), (r) => alert(`${r.synced} model disinkron`))

  async function saveProvider(v: Values) {
    if (editP === 'new') await api('POST', '/providers', v)
    else await api('PUT', `/providers/${editP!.id}`, v)
    await providers.refetch()
  }
  async function saveConn(v: Values) {
    const body = { ...v, provider_id: editC!.provider }
    if (editC!.conn) await api('PUT', `/connections/${editC!.conn.id}`, body)
    else await api('POST', '/connections', body)
    await conns.refetch()
  }

  return (
    <Page title="Providers" actions={<button className="btn btn-primary" onClick={() => setEditP('new')}>Tambah provider</button>}>
      {providers.data?.length === 0 && <Card>Belum ada provider.</Card>}
      {providers.data?.map((p) => {
        const mine = models.data?.filter((m) => m.provider_id === p.id) ?? []
        return (
          <Card key={p.id}>
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <div>
                <span className="font-medium">{p.name}</span>{' '}
                <span className="text-muted">{p.kind} · <code>{p.prefix}/…</code> · {p.base_url || 'bawaan'} {!p.is_active && '· nonaktif'}</span>
              </div>
              <div className="flex flex-wrap gap-1">
                <button className="btn" onClick={() => test.mutate(`/providers/${p.id}/test`)}>Tes</button>
                {p.kind === 'antigravity'
                  ? <button className="btn" onClick={() => setOauth(p.id)}>Hubungkan akun Google</button>
                  : <>
                    <button className="btn" onClick={() => sync.mutate(p.id)}>Sinkron model</button>
                    <button className="btn" onClick={() => setEditC({ provider: p.id })}>Tambah koneksi</button>
                  </>}
                <button className="btn" onClick={() => setEditP(p)}>Ubah</button>
                <Confirm what={p.name} onYes={() => del.mutate(`/providers/${p.id}`)} />
              </div>
            </div>
            <Table head={['Koneksi', 'Kunci', 'Prioritas', 'Status', 'Error terakhir', '']}
              rows={(conns.data?.filter((c) => c.provider_id === p.id) ?? []).map((c) => [
                c.name, <code>{c.secret_hint || '—'}</code>, c.priority,
                <Status on={c.is_active && !(new Date(c.cooldown_until).getTime() > Date.now())}>
                  {!c.is_active ? 'nonaktif' : new Date(c.cooldown_until).getTime() > Date.now() ? `cooldown s/d ${when(c.cooldown_until)}` : 'aktif'}
                </Status>,
                <span className="text-xs text-muted">{c.last_error ? `${c.last_error} (${when(c.last_error_at)})` : '—'}</span>,
                <div className="flex justify-end gap-1">
                  <button className="btn" onClick={() => test.mutate(`/connections/${c.id}/test`)}>Tes</button>
                  <button className="btn" onClick={() => post.mutate(`/connections/${c.id}/reset-cooldown`)}>Reset</button>
                  <button className="btn" onClick={() => setEditC({ provider: p.id, conn: c })}>Ubah</button>
                  <Confirm what={c.name} onYes={() => del.mutate(`/connections/${c.id}`)} />
                </div>,
              ])} />
            <div className="mt-2 flex flex-wrap items-center gap-1 text-xs">
              <span className="text-muted">Model ({mine.length}):</span>
              {mine.slice(0, 40).map((m) => (
                <button key={m.id} title="Hapus" className="btn py-0" onClick={() => window.confirm(`Hapus model ${m.model_id}?`) && del.mutate(`/models/${m.id}`)}>{m.model_id}</button>
              ))}
              {mine.length > 40 && <span className="text-muted">+{mine.length - 40} lagi</span>}
              <button className="btn py-0" onClick={() => setAddModel(p.id)}>+ custom</button>
            </div>
          </Card>
        )
      })}
      {editP && <FormModal title="Provider" fields={providerFields} initial={editP === 'new' ? { is_active: true } : editP} onSubmit={saveProvider} onClose={() => setEditP(null)} />}
      {editC && <FormModal title="Koneksi" fields={connFields} initial={editC.conn ?? { is_active: true, priority: 100 }} onSubmit={saveConn} onClose={() => setEditC(null)} />}
      {addModel !== null && <FormModal title="Model custom" fields={[{ name: 'model_id', label: 'ID model', required: true }]}
        onSubmit={async (v) => { await api('POST', '/models', { ...v, provider_id: addModel }); await models.refetch() }} onClose={() => setAddModel(null)} />}
      {oauth !== null && <OAuth provider={oauth} onClose={() => { setOauth(null); void conns.refetch() }} />}
    </Page>
  )
}

function OAuth({ provider, onClose }: { provider: number; onClose: () => void }) {
  const start = useGet<{ url: string; state: string }>('/oauth/antigravity/start')
  return (
    <Modal title="Hubungkan akun Antigravity" onClose={onClose}>
      <ol className="mb-3 list-decimal space-y-1 pl-4">
        <li>{start.data ? <a className="text-bronze underline" href={start.data.url} target="_blank" rel="noreferrer">Masuk dengan Google</a> : (start.error?.message ?? 'Menyiapkan tautan…')}</li>
        <li>Setelah diarahkan ke <code>localhost</code> (halamannya boleh gagal dimuat), salin seluruh URL di address bar.</li>
        <li>Tempel di bawah.</li>
      </ol>
      <FormModalInline onSubmit={async (v) => { await api('POST', '/oauth/antigravity/exchange', { provider_id: provider, name: v.name, redirect_url: v.url }) }} onDone={onClose} />
    </Modal>
  )
}

function FormModalInline({ onSubmit, onDone }: { onSubmit: (v: Values) => Promise<void>; onDone: () => void }) {
  const [v, setV] = useState({ name: '', url: '' })
  const run = useAction(() => onSubmit(v), onDone)
  return (
    <div className="space-y-2">
      <input className="input" placeholder="Nama koneksi (opsional)" value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} />
      <input className="input" placeholder="http://localhost:51121/oauth-callback?code=…" value={v.url} onChange={(e) => setV({ ...v, url: e.target.value })} />
      <button className="btn btn-primary" disabled={!v.url || run.isPending} onClick={() => run.mutate()}>Hubungkan</button>
    </div>
  )
}
