import { useState } from 'react'
import { api, coolingDown, isReady, useAction, useGet, type Connection, type Model, type Provider, type TestResult } from '../api'
import { ask, toast } from '../notify'
import { copy, FormModal, Labeled, Menu, Modal, Page, Status, Table, When, type Field, type Values } from '../ui'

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
  const [addModel, setAddModel] = useState<Provider | null>(null)
  const [oauth, setOauth] = useState<number | null>(null)
  const del = useAction((path: string) => api('DELETE', path))
  const bulkDel = useAction((ids: number[]) => api<{ deleted: number }>('POST', '/models/bulk-delete', { ids }), (r) => toast(`${r.deleted} model dihapus`))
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
              <Models
                prefix={p.prefix}
                list={models.data?.filter((m) => m.provider_id === p.id) ?? []}
                canSync={!google}
                syncing={sync.isPending && sync.variables === p.id}
                deleting={bulkDel.isPending}
                onSync={() => sync.mutate(p.id)}
                onAdd={() => setAddModel(p)}
                onDelete={async (m) => { if (await ask(`Hapus model ${m.model_id}?`, 'Hapus')) del.mutate(`/models/${m.id}`) }}
                onBulkDelete={async (ids) => {
                  if (!await ask(`Hapus ${ids.length} model terpilih?`, `Hapus ${ids.length} model`)) return false
                  await bulkDel.mutateAsync(ids)
                  return true
                }}
              />
              </div>
            </section>
          )
        })}
      </div>
      {editP && <FormModal title="Provider" fields={providerFields} initial={editP === 'new' ? { is_active: true } : editP} onSubmit={saveProvider} onClose={() => setEditP(null)} />}
      {editC && <FormModal title="Koneksi" fields={connFields} initial={editC.conn ?? { is_active: true, priority: 100 }} onSubmit={saveConn} onClose={() => setEditC(null)} />}
      {addModel && (
        <AddModelsModal
          provider={addModel}
          existing={models.data?.filter((m) => m.provider_id === addModel.id).map((m) => m.model_id) ?? []}
          onDone={async () => { await models.refetch(); setAddModel(null) }}
          onClose={() => setAddModel(null)}
        />
      )}
      {oauth !== null && <OAuth provider={oauth} onClose={() => { setOauth(null); void conns.refetch() }} />}
    </Page>
  )
}

function Models({ prefix, list, canSync, syncing, deleting, onSync, onAdd, onDelete, onBulkDelete }: {
  prefix: string; list: Model[]; canSync: boolean; syncing: boolean; deleting: boolean
  onSync: () => void; onAdd: () => void; onDelete: (m: Model) => void; onBulkDelete: (ids: number[]) => Promise<boolean>
}) {
  const [filter, setFilter] = useState('')
  const [expanded, setExpanded] = useState(false)
  const [selecting, setSelecting] = useState(false)
  const [picked, setPicked] = useState<number[]>([])
  const shown = list.filter((m) => m.model_id.toLowerCase().includes(filter.toLowerCase()))
  const limit = 12
  const visible = filter || expanded || selecting ? shown : shown.slice(0, limit)
  const validPicked = picked.filter((id) => list.some((m) => m.id === id))
  const pickedSet = new Set(validPicked)

  const toggle = (id: number) => setPicked((p) => p.includes(id) ? p.filter((x) => x !== id) : [...p, id])
  const exitSelect = () => { setSelecting(false); setPicked([]) }

  return (
    <div className="mt-5 border-t border-line pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
          <span className="font-medium">Model <span className="font-normal text-muted tabular-nums">({list.length})</span></span>
          {selecting
            ? <span className="text-xs text-muted tabular-nums">{validPicked.length} dipilih</span>
            : list.length > 0 && <span className="text-xs text-muted">Klik model untuk salin ID</span>}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {list.length > 8 && <input className="input !min-h-8 !w-44 py-1 text-xs" aria-label="Cari model" placeholder="Cari model…" value={filter} onChange={(e) => setFilter(e.target.value)} />}
          {selecting ? (
            <>
              <button type="button" className="btn !min-h-8 px-3 text-xs" onClick={() => setPicked(shown.map((m) => m.id))}>Pilih semua ({shown.length})</button>
              {validPicked.length > 0 && <button type="button" className="btn !min-h-8 px-3 text-xs" onClick={() => setPicked([])}>Kosongkan</button>}
              <button type="button" className="btn btn-danger !min-h-8 px-3 text-xs" disabled={validPicked.length === 0 || deleting}
                onClick={async () => { if (await onBulkDelete(validPicked)) exitSelect() }}>Hapus ({validPicked.length})</button>
              <button type="button" className="btn !min-h-8 px-3 text-xs" onClick={exitSelect}>Selesai</button>
            </>
          ) : (
            <>
              {list.length > 0 && <button type="button" className="btn !min-h-8 px-3 text-xs" onClick={() => { setSelecting(true); setPicked([]) }}>Pilih</button>}
              {canSync && <button type="button" className="btn !min-h-8 px-3 text-xs" disabled={syncing} onClick={onSync}>{syncing ? 'Menyinkron…' : 'Sinkron model'}</button>}
              <button type="button" className="btn !min-h-8 px-3 text-xs" onClick={onAdd}>+ Tambah model</button>
            </>
          )}
        </div>
      </div>
      {list.length === 0 ? (
        <p className="mt-3 rounded-md border border-dashed border-line px-3.5 py-2.5 text-muted">
          {canSync ? 'Belum ada model. Klik Sinkron model untuk mengambil daftar dari provider, atau tambah manual.' : 'Belum ada model. Klik + Tambah model untuk mendaftarkan ID model.'}
        </p>
      ) : shown.length === 0 ? (
        <p className="mt-3 text-muted">Tidak ada model yang cocok dengan “{filter}”.</p>
      ) : (
        <>
          <ul className="mt-3 flex flex-wrap gap-2">
            {visible.map((m) => selecting ? (
              <li key={m.id} className="max-w-full">
                <label className={`inline-flex min-h-8 max-w-full cursor-pointer items-center gap-2 rounded-md border px-2.5 font-mono text-[13px] transition-colors ${pickedSet.has(m.id) ? 'border-bronze bg-bronze/12 text-cream' : 'border-line bg-surface text-cream hover:border-cream/25'}`}>
                  <input type="checkbox" className="size-3.5 shrink-0" checked={pickedSet.has(m.id)} onChange={() => toggle(m.id)} />
                  <span className="truncate"><span className="text-muted">{prefix}/</span>{m.model_id}</span>
                </label>
              </li>
            ) : (
              <li key={m.id} className="inline-flex max-w-full items-center gap-1 rounded-md border border-line bg-surface pl-2.5 pr-1">
                <button type="button" className="min-h-8 min-w-0 cursor-pointer truncate font-mono text-[13px] transition-colors hover:text-bronze"
                  title={`Salin ${prefix}/${m.model_id}`} onClick={() => copy(`${prefix}/${m.model_id}`)}>
                  <span className="text-muted">{prefix}/</span>{m.model_id}
                </button>
                <button type="button" className="inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-muted transition-colors hover:bg-cream/8 hover:text-danger"
                  aria-label={`Hapus ${m.model_id}`} onClick={() => onDelete(m)}>×</button>
              </li>
            ))}
          </ul>
          {!filter && !selecting && shown.length > limit && (
            <button type="button" className="link mt-3 text-xs" onClick={() => setExpanded((e) => !e)}>
              {expanded ? 'Tampilkan lebih sedikit' : `Tampilkan semua ${shown.length} model`}
            </button>
          )}
        </>
      )}
    </div>
  )
}

function AddModelsModal({ provider, existing, onDone, onClose }: {
  provider: Provider; existing: string[]; onDone: () => Promise<void>; onClose: () => void
}) {
  const canList = provider.kind !== 'antigravity'
  const upstream = useGet<string[]>(canList ? `/providers/${provider.id}/upstream-models` : '/model-names')
  const [search, setSearch] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [manual, setManual] = useState('')
  const existingSet = new Set(existing)
  const upstreamList = canList ? (upstream.data ?? []) : []
  const filtered = upstreamList.filter((id) => id.toLowerCase().includes(search.toLowerCase()))
  const selectable = filtered.filter((id) => !existingSet.has(id))
  const pickedSet = new Set(picked)

  const manualIds = manual.split('\n').map((s) => s.trim()).filter(Boolean)
  const toAdd = Array.from(new Set([...picked, ...manualIds]))
  const save = useAction(
    () => api<{ added: number }>('POST', '/models/bulk', { provider_id: provider.id, model_ids: toAdd }),
    async (r) => { toast(`${r.added} model ditambahkan`); await onDone() },
  )

  const toggle = (id: string) => setPicked((p) => p.includes(id) ? p.filter((x) => x !== id) : [...p, id])

  return (
    <Modal title={`Tambah model · ${provider.name}`} onClose={onClose}>
      <div className="space-y-5">
        {canList && (
          <div>
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <span className="font-medium">Dari provider</span>
              <div className="flex items-center gap-3 text-xs">
                {upstreamList.length > 0 && selectable.length > 0 && (
                  <button type="button" className="link" onClick={() => setPicked((p) => Array.from(new Set([...p, ...selectable])))}>
                    Pilih semua ({selectable.length})
                  </button>
                )}
                {picked.length > 0 && (
                  <button type="button" className="link" onClick={() => setPicked([])}>Kosongkan ({picked.length})</button>
                )}
                <button type="button" className="link" disabled={upstream.isFetching} onClick={() => void upstream.refetch()}>
                  {upstream.isFetching ? 'Memuat…' : 'Muat ulang'}
                </button>
              </div>
            </div>
            {upstream.isPending ? (
              <p className="rounded-md border border-line bg-bg px-3.5 py-3 text-muted">Mengambil daftar model dari provider…</p>
            ) : upstream.error ? (
              <p className="rounded-md border border-danger/40 bg-bg px-3.5 py-2.5 text-danger">
                Gagal mengambil daftar: {upstream.error.message}. Anda tetap bisa menambah manual di bawah.
              </p>
            ) : upstreamList.length === 0 ? (
              <p className="rounded-md border border-line bg-bg px-3.5 py-2.5 text-muted">Provider tidak mengembalikan daftar model.</p>
            ) : (
              <div className="space-y-2">
                <input className="input" aria-label="Cari model dari provider" placeholder={`Cari dari ${upstreamList.length} model…`} value={search} onChange={(e) => setSearch(e.target.value)} />
                <ul className="max-h-56 divide-y divide-line overflow-y-auto rounded-md border border-line bg-bg">
                  {filtered.length === 0 && <li className="px-3 py-2.5 text-muted">Tidak ada model yang cocok.</li>}
                  {filtered.map((id) => {
                    const has = existingSet.has(id)
                    const checked = has || pickedSet.has(id)
                    return (
                      <li key={id}>
                        <label className={`flex min-h-9 items-center justify-between gap-2 px-3 py-1.5 font-mono text-[13px] ${has ? 'text-muted' : 'cursor-pointer hover:bg-cream/4'}`}>
                          <span className="flex min-w-0 items-center gap-2.5">
                            <input type="checkbox" className="size-4 shrink-0" disabled={has} checked={checked} onChange={() => toggle(id)} />
                            <span className="truncate">{id}</span>
                          </span>
                          {has && <span className="shrink-0 font-sans text-xs text-muted">sudah ada</span>}
                        </label>
                      </li>
                    )
                  })}
                </ul>
              </div>
            )}
          </div>
        )}
        <Labeled label="Tambah manual (satu ID per baris)" hint={`Dipanggil klien sebagai ${provider.prefix}/<id-model>.`}>
          <textarea className="input font-mono" rows={3} placeholder={'gpt-4o-mini\nclaude-sonnet-4-5'} value={manual} onChange={(e) => setManual(e.target.value)} />
        </Labeled>
        <div className="flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>Batal</button>
          <button type="button" className="btn btn-primary" disabled={toAdd.length === 0 || save.isPending} onClick={() => save.mutate()}>
            {save.isPending ? 'Menyimpan…' : toAdd.length > 0 ? `Tambah ${toAdd.length} model` : 'Tambah'}
          </button>
        </div>
      </div>
    </Modal>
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
