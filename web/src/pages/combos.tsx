import { useState } from 'react'
import { api, isReady, useAction, useGet, type Alias, type Combo, type Connection, type Provider } from '../api'
import { FormModal, Labeled, Menu, Modal, Page, Section, Status, Table } from '../ui'

export function Combos() {
  const combos = useGet<Combo[]>('/combos')
  const aliases = useGet<Alias[]>('/aliases')
  const [edit, setEdit] = useState<Partial<Combo> | null>(null)
  const [alias, setAlias] = useState(false)
  const del = useAction((path: string) => api('DELETE', path))

  return (
    <Page title="Combos & Aliases" note="Nama buatan sendiri yang diterima gateway sebagai nama model."
      actions={<button className="btn btn-primary" onClick={() => setEdit({ name: '', strategy: 'fallback', sticky_limit: 1, models: [] })}>Tambah combo</button>}>
      <Section title="Combo" note="Satu nama untuk beberapa model.">
        {!combos.data ? <p className="text-muted">Memuat…</p> : combos.data.length === 0 ? <p className="text-muted">Belum ada combo. Buat satu agar request pindah sendiri saat sebuah model gagal.</p> : (
          <ul>
            {combos.data.map((c) => (
              <li key={c.id} className="relative grid gap-x-12 gap-y-5 border-t border-line py-8 pr-12 xl:grid-cols-[17rem_minmax(0,1fr)]">
                <div>
                  <h3 className="text-3xl font-bold tracking-tight break-words">{c.name}</h3>
                  <p className="mt-1 text-muted">{c.strategy === 'round-robin' ? `Bergantian tiap ${c.sticky_limit} request` : 'Berurutan, pindah saat gagal'}</p>
                </div>
                <Route combo={c} />
                <div className="absolute top-7 right-0">
                  <Menu label={c.name} items={[
                    { label: 'Ubah', run: () => setEdit(c) },
                    { label: 'Hapus', confirm: `Hapus combo ${c.name}?`, run: () => del.mutate(`/combos/${c.id}`) },
                  ]} />
                </div>
              </li>
            ))}
          </ul>
        )}
      </Section>
      <Section title="Alias" note="Nama lain untuk satu model atau combo." actions={<button className="btn" onClick={() => setAlias(true)}>Tambah alias</button>}>
        <Table empty="Belum ada alias." head={['Alias', 'Target', { label: 'Tindakan', act: true }]}
          rows={aliases.data?.map((a) => [a.alias, a.target,
            <Menu label={a.alias} items={[{ label: 'Hapus', confirm: `Hapus alias ${a.alias}?`, run: () => del.mutate(`/aliases/${a.alias.split('/').map(encodeURIComponent).join('/')}`) }]} />])} />
      </Section>
      {edit && <ComboEditor combo={edit} onClose={() => setEdit(null)} />}
      {alias && <FormModal title="Alias" fields={[{ name: 'alias', label: 'Nama alias', required: true }, { name: 'target', label: 'Target (prefix/model atau combo)', required: true }]}
        onSubmit={async (v) => { await api('POST', '/aliases', v); await aliases.refetch() }} onClose={() => setAlias(false)} />}
    </Page>
  )
}

/** The targets; a fallback steps down one stair per attempt. */
function Route({ combo }: { combo: Combo }) {
  const providers = useGet<Provider[]>('/providers')
  const conns = useGet<Connection[]>('/connections', 30_000)
  const ready = (target: string) => {
    const p = providers.data?.find((x) => target.startsWith(x.prefix + '/'))
    return !!p?.is_active && !!conns.data?.some((c) => c.provider_id === p.id && isReady(c))
  }
  return (
    <ol className="text-base">
      {combo.models.map((m, i) => (
        <li key={`${m}-${i}`} className="flex min-h-9 items-center gap-3"
          style={{ paddingLeft: combo.strategy === 'fallback' ? `${Math.min(i, 6) * 1.75}rem` : 0 }}>
          {combo.strategy === 'fallback' && i > 0 && (
            <svg width="14" height="22" fill="none" stroke="var(--color-bronze)" strokeWidth="1.5" className="-mt-3 shrink-0" aria-hidden="true"><path d="M1 0V21H14" /></svg>
          )}
          <span className={`min-w-0 break-all ${ready(m) ? '' : 'text-muted'}`}>{m}</span>
          {ready(m) && <Status on>siap</Status>}
        </li>
      ))}
    </ol>
  )
}

function ComboEditor({ combo, onClose }: { combo: Partial<Combo>; onClose: () => void }) {
  const names = useGet<string[]>('/model-names')
  const [c, setC] = useState(combo)
  const [drag, setDrag] = useState<number | null>(null)
  const [next, setNext] = useState('')
  const models = c.models ?? []
  const set = (m: string[]) => setC({ ...c, models: m })
  const move = (from: number, to: number) => {
    if (to < 0 || to >= models.length) return
    const m = [...models]
    m.splice(to, 0, ...m.splice(from, 1))
    set(m)
  }
  const add = () => { if (next.trim()) { set([...models, next.trim()]); setNext('') } }
  const save = useAction(() => c.id ? api('PUT', `/combos/${c.id}`, c) : api('POST', '/combos', c), onClose)

  return (
    <Modal title={c.id ? 'Ubah combo' : 'Combo baru'} onClose={onClose}>
      <div className="space-y-5">
        <Labeled label="Nama"><input className="input" value={c.name} onChange={(e) => setC({ ...c, name: e.target.value })} /></Labeled>
        <Labeled label="Strategi">
          <select className="input" value={c.strategy} onChange={(e) => setC({ ...c, strategy: e.target.value })}>
            <option value="fallback">Berurutan, pindah saat gagal (fallback)</option>
            <option value="round-robin">Bergantian (round-robin)</option>
          </select>
        </Labeled>
        {c.strategy === 'round-robin' && (
          <Labeled label="Request berturut-turut per target">
            <input className="input" type="number" min={1} value={c.sticky_limit} onChange={(e) => setC({ ...c, sticky_limit: Number(e.target.value) })} />
          </Labeled>
        )}
        <div>
          <p className="mb-1.5 font-medium">Target, sesuai urutan</p>
          <ol className="space-y-1">
            {models.map((m, i) => (
              <li key={`${m}-${i}`} draggable onDragStart={() => setDrag(i)} onDragOver={(e) => e.preventDefault()}
                onDrop={() => { if (drag !== null) move(drag, i); setDrag(null) }}
                className="flex cursor-grab items-center rounded-md bg-bg pl-3">
                <span className="min-w-0 flex-1 break-all">{m}</span>
                <button type="button" className="icon-btn" aria-label={`Naikkan ${m}`} disabled={i === 0} onClick={() => move(i, i - 1)}>↑</button>
                <button type="button" className="icon-btn" aria-label={`Turunkan ${m}`} disabled={i === models.length - 1} onClick={() => move(i, i + 1)}>↓</button>
                <button type="button" className="icon-btn" aria-label={`Keluarkan ${m}`} onClick={() => set(models.filter((_, j) => j !== i))}>×</button>
              </li>
            ))}
          </ol>
          <div className="mt-2 flex gap-2">
            <input className="input" list="model-names" aria-label="Target baru" placeholder="prefix/model atau alias" value={next}
              onChange={(e) => setNext(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && add()} />
            <datalist id="model-names">{names.data?.map((n) => <option key={n} value={n} />)}</datalist>
            <button type="button" className="btn" disabled={!next.trim()} onClick={add}>Tambah</button>
          </div>
        </div>
        <div className="flex justify-end gap-2">
          <button className="btn" onClick={onClose}>Batal</button>
          <button className="btn btn-primary" disabled={!c.name || models.length === 0 || save.isPending} onClick={() => save.mutate()}>Simpan</button>
        </div>
      </div>
    </Modal>
  )
}
