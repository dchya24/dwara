import { useState } from 'react'
import { api, coolingDown, isReady, useAction, useGet, type Connection, type Model, type Provider, type TestResult } from '../api'
import { ask, toast } from '../notify'
import { FormModal, Labeled, Menu, Modal, Page, Status, Table, When, type Field, type Values } from '../ui'

const providerFields: Field[] = [
  { name: 'kind', label: 'Jenis', type: 'select', options: [{ value: 'openai', label: 'OpenAI-compatible' }, { value: 'anthropic', label: 'Anthropic-compatible' }, { value: 'antigravity', label: 'Antigravity (Google OAuth)' }] },
  { name: 'name', label: 'Nama', required: true },
  { name: 'prefix', label: 'Prefix model', hint: 'Prefix or membuat modelnya dipanggil sebagai or/nama-model.', required: true },
  { name: 'base_url', label: 'Base URL', hint: 'Kosongkan untuk Antigravity.', placeholder: 'https://api.openai.com/v1' },
  { name: 'is_active', label: 'Aktif', type: 'checkbox' },
]

const connFields: Field[] = [
  { name: 'name', label: 'Nama', required: true },
  { name: 'api_key', label: 'API key', hint: 'Saat mengubah koneksi, kosongkan agar key lama tetap dipakai.', type: 'password' },
  { name: 'priority', label: 'Prioritas', hint: 'Angka lebih kecil dipakai lebih dulu.', type: 'number' },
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
  const test = useAction((path: string) => api<TestResult>('POST', path, {}), (r) => r.ok ? toast('Koneksi berhasil') : toast(`Tes gagal: ${r.error}`, true))
  const sync = useAction((id: number) => api<{ synced: number }>('POST', `/providers/${id}/sync-models`, {}), (r) => toast(`${r.synced} model disinkron`))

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
      {!providers.data && <p className="text-muted">Memuat…</p>}
      {providers.data?.length === 0 && <p className="text-muted">Belum ada provider. Tambahkan satu, lalu isi koneksinya dengan API key.</p>}
      <div>
        {providers.data?.map((p) => {
          const google = p.kind === 'antigravity'
          const connect = () => google ? setOauth(p.id) : setEditC({ provider: p.id })
          return (
            <section key={p.id} className="grid gap-x-12 gap-y-6 border-t border-line py-10 first:border-0 first:pt-0 xl:grid-cols-[17rem_minmax(0,1fr)]">
              <div>
                <h2 className={`text-3xl break-words ${p.is_active ? '' : 'text-muted'}`}>{p.name}{!p.is_active && ', nonaktif'}</h2>
                <p className="mt-2"><code>{p.prefix}/nama-model</code></p>
                {p.base_url && <p className="break-all text-muted">{p.base_url}</p>}
                <div className="mt-4 flex gap-1">
                  <button className="btn" onClick={connect}>{google ? 'Hubungkan akun Google' : 'Tambah koneksi'}</button>
                  <Menu label={p.name} items={[
                    { label: 'Tes provider', run: () => test.mutate(`/providers/${p.id}/test`) },
                    ...(google ? [] : [{ label: 'Sinkron model', run: () => sync.mutate(p.id) }]),
                    { label: 'Ubah', run: () => setEditP(p) },
                    { label: 'Hapus', confirm: `Hapus provider ${p.name} beserta koneksi dan modelnya?`, run: () => del.mutate(`/providers/${p.id}`) },
                  ]} />
                </div>
              </div>
              <div className="aligned min-w-0">
              <Table empty="Belum ada koneksi." head={['Koneksi', 'Kunci', { label: 'Prioritas', num: true }, 'Status', { label: 'Tindakan', act: true }]}
                rows={conns.data?.filter((c) => c.provider_id === p.id).map((c) => [
                  c.name, c.secret_hint ? <code>{c.secret_hint}</code> : <span className="text-muted">tidak ada</span>, c.priority,
                  <div className="min-w-0">
                    <Status on={isReady(c)} bad={c.is_active && coolingDown(c)}>
                      {!c.is_active ? 'nonaktif' : coolingDown(c) ? <span>cooldown sampai <When at={c.cooldown_until} /></span> : 'siap'}
                    </Status>
                    {c.last_error && <p className="break-words text-muted">{c.last_error}, <When at={c.last_error_at} /></p>}
                  </div>,
                  <Menu label={c.name} items={[
                    { label: 'Tes koneksi', run: () => test.mutate(`/connections/${c.id}/test`) },
                    { label: 'Reset cooldown', run: () => post.mutate(`/connections/${c.id}/reset-cooldown`) },
                    { label: 'Ubah', run: () => setEditC({ provider: p.id, conn: c }) },
                    { label: 'Hapus', confirm: `Hapus koneksi ${c.name}?`, run: () => del.mutate(`/connections/${c.id}`) },
                  ]} />,
                ])} />
              <Models list={models.data?.filter((m) => m.provider_id === p.id) ?? []} onAdd={() => setAddModel(p.id)}
                onDelete={async (m) => { if (await ask(`Hapus model ${m.model_id}?`, 'Hapus')) del.mutate(`/models/${m.id}`) }} />
              </div>
            </section>
          )
        })}
      </div>
      {editP && <FormModal title="Provider" fields={providerFields} initial={editP === 'new' ? { is_active: true } : editP} onSubmit={saveProvider} onClose={() => setEditP(null)} />}
      {editC && <FormModal title="Koneksi" fields={connFields} initial={editC.conn ?? { is_active: true, priority: 100 }} onSubmit={saveConn} onClose={() => setEditC(null)} />}
      {addModel !== null && <FormModal title="Tambah model" fields={[{ name: 'model_id', label: 'ID model', required: true }]}
        onSubmit={async (v) => { await api('POST', '/models', { ...v, provider_id: addModel }); await models.refetch() }} onClose={() => setAddModel(null)} />}
      {oauth !== null && <OAuth provider={oauth} onClose={() => { setOauth(null); void conns.refetch() }} />}
    </Page>
  )
}

/** Closed it names the first few models; open it lists, filters and removes them. */
function Models({ list, onAdd, onDelete }: { list: Model[]; onAdd: () => void; onDelete: (m: Model) => void }) {
  const [filter, setFilter] = useState('')
  const shown = list.filter((m) => m.model_id.toLowerCase().includes(filter.toLowerCase()))
  return (
    <details className="group">
      <summary className="flex min-h-9 cursor-pointer items-center gap-3 border-t border-line">
        <span className="shrink-0 font-medium">{list.length} model</span>
        <span className="truncate text-muted group-open:hidden">{list.slice(0, 8).map((m) => m.model_id).join(', ')}</span>
        <svg width="12" height="12" fill="none" stroke="currentColor" strokeWidth="1.5" className="ml-auto shrink-0 group-open:rotate-180" aria-hidden="true"><path d="M2 4l4 4 4-4" /></svg>
      </summary>
      <div className="pt-3">
        <div className="mb-2 flex flex-wrap gap-2">
          {list.length > 12 && <input className="input !w-60" aria-label="Cari model" placeholder="Cari model" value={filter} onChange={(e) => setFilter(e.target.value)} />}
          <button className="btn" onClick={onAdd}>Tambah model manual</button>
        </div>
        <ul className="grid max-h-80 gap-x-6 overflow-y-auto sm:grid-cols-2 lg:grid-cols-3">
          {shown.map((m) => (
            <li key={m.id} className="flex items-center justify-between gap-2">
              <span className="min-w-0 truncate" title={m.model_id}>{m.model_id}</span>
              <button className="icon-btn" aria-label={`Hapus ${m.model_id}`} onClick={() => onDelete(m)}>×</button>
            </li>
          ))}
        </ul>
      </div>
    </details>
  )
}

function OAuth({ provider, onClose }: { provider: number; onClose: () => void }) {
  const start = useGet<{ url: string; state: string }>('/oauth/antigravity/start')
  return (
    <Modal title="Hubungkan akun Antigravity" onClose={onClose}>
      <ol className="mb-5 list-decimal space-y-2 pl-5">
        <li>{start.data ? <a className="link" href={start.data.url} target="_blank" rel="noreferrer">Masuk dengan Google</a> : (start.error?.message ?? 'Menyiapkan tautan…')}</li>
        <li>Setelah diarahkan ke <code>localhost</code> (halamannya boleh gagal dimuat), salin seluruh URL di address bar.</li>
        <li>Tempel di bawah.</li>
      </ol>
      <FormModalInline onSubmit={async (v) => { await api('POST', '/oauth/antigravity/exchange', { provider_id: provider, name: v.name, redirect_url: v.url }) }} onDone={onClose} onCancel={onClose} />
    </Modal>
  )
}

function FormModalInline({ onSubmit, onDone, onCancel }: { onSubmit: (v: Values) => Promise<void>; onDone: () => void; onCancel: () => void }) {
  const [v, setV] = useState({ name: '', url: '' })
  const run = useAction(() => onSubmit(v), onDone)
  return (
    <div className="space-y-5">
      <Labeled label="URL dari address bar"><input className="input" placeholder="http://localhost:51121/oauth-callback?code=…" value={v.url} onChange={(e) => setV({ ...v, url: e.target.value })} /></Labeled>
      <Labeled label="Nama koneksi (opsional)"><input className="input" value={v.name} onChange={(e) => setV({ ...v, name: e.target.value })} /></Labeled>
      <div className="flex justify-end gap-2">
        <button className="btn" onClick={onCancel}>Batal</button>
        <button className="btn btn-primary" disabled={!v.url || run.isPending} onClick={() => run.mutate()}>Hubungkan</button>
      </div>
    </div>
  )
}
