import { useState } from 'react'
import { api, useAction, useGet, type Alias, type Combo } from '../api'
import { Card, Confirm, FormModal, Modal, Page, Table } from '../ui'

export function Combos() {
  const combos = useGet<Combo[]>('/combos')
  const aliases = useGet<Alias[]>('/aliases')
  const [edit, setEdit] = useState<Partial<Combo> | null>(null)
  const [alias, setAlias] = useState(false)
  const del = useAction((path: string) => api('DELETE', path))

  return (
    <Page title="Combos & Aliases" actions={<>
      <button className="btn" onClick={() => setAlias(true)}>Tambah alias</button>
      <button className="btn btn-primary" onClick={() => setEdit({ name: '', strategy: 'fallback', sticky_limit: 1, models: [] })}>Tambah combo</button>
    </>}>
      <Card title="Combo">
        <Table head={['Nama', 'Strategi', 'Target', '']}
          rows={(combos.data ?? []).map((c) => [
            c.name, c.strategy === 'round-robin' ? `round-robin (sticky ${c.sticky_limit})` : c.strategy, c.models.join(' → '),
            <div className="flex justify-end gap-1">
              <button className="btn" onClick={() => setEdit(c)}>Ubah</button>
              <Confirm what={c.name} onYes={() => del.mutate(`/combos/${c.id}`)} />
            </div>,
          ])} />
      </Card>
      <Card title="Alias">
        <Table head={['Alias', 'Target', '']}
          rows={(aliases.data ?? []).map((a) => [a.alias, a.target,
            <div className="flex justify-end"><Confirm what={a.alias} onYes={() => del.mutate(`/aliases/${a.alias.split('/').map(encodeURIComponent).join('/')}`)} /></div>])} />
      </Card>
      {edit && <ComboEditor combo={edit} onClose={() => setEdit(null)} />}
      {alias && <FormModal title="Alias" fields={[{ name: 'alias', label: 'Nama alias', required: true }, { name: 'target', label: 'Target (prefix/model atau combo)', required: true }]}
        onSubmit={async (v) => { await api('POST', '/aliases', v); await aliases.refetch() }} onClose={() => setAlias(false)} />}
    </Page>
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
      <div className="space-y-3">
        <input className="input" placeholder="Nama combo" value={c.name} onChange={(e) => setC({ ...c, name: e.target.value })} />
        <select className="input" value={c.strategy} onChange={(e) => setC({ ...c, strategy: e.target.value })}>
          <option value="fallback">fallback</option>
          <option value="round-robin">round-robin</option>
        </select>
        {c.strategy === 'round-robin' && (
          <label className="block">Sticky (request berturut per target)
            <input className="input" type="number" min={1} value={c.sticky_limit} onChange={(e) => setC({ ...c, sticky_limit: Number(e.target.value) })} />
          </label>
        )}
        <ol className="space-y-1">
          {models.map((m, i) => (
            <li key={`${m}-${i}`} draggable onDragStart={() => setDrag(i)} onDragOver={(e) => e.preventDefault()}
              onDrop={() => { if (drag !== null) move(drag, i); setDrag(null) }}
              className="flex cursor-grab items-center gap-1 rounded border border-zinc-200 px-2 py-1 dark:border-zinc-700">
              <span className="flex-1">{i + 1}. {m}</span>
              <button className="btn py-0" aria-label="Naik" onClick={() => move(i, i - 1)}>↑</button>
              <button className="btn py-0" aria-label="Turun" onClick={() => move(i, i + 1)}>↓</button>
              <button className="btn btn-danger py-0" aria-label="Hapus" onClick={() => set(models.filter((_, j) => j !== i))}>×</button>
            </li>
          ))}
        </ol>
        <div className="flex gap-1">
          <input className="input" list="model-names" placeholder="prefix/model atau alias" value={next}
            onChange={(e) => setNext(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && add()} />
          <datalist id="model-names">{names.data?.map((n) => <option key={n} value={n} />)}</datalist>
          <button className="btn" onClick={add}>Tambah</button>
        </div>
        <div className="flex justify-end gap-2">
          <button className="btn" onClick={onClose}>Batal</button>
          <button className="btn btn-primary" disabled={!c.name || models.length === 0 || save.isPending} onClick={() => save.mutate()}>Simpan</button>
        </div>
      </div>
    </Modal>
  )
}
