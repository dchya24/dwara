import { Link } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { api, useAction, useGet, type Quota, type User } from '../api'
import { useUser } from '../main'
import { FormModal, Menu, Page, Segment, Status, Table, When, type Field, type Values } from '../ui'

export function QuotaPage() {
  const q = useGet<Quota[]>('/quota', 30_000)
  const refresh = useAction(() => api('POST', '/quota/refresh', {}))
  return (
    <Page title="Quota Antigravity" actions={<button className="btn" disabled={refresh.isPending} onClick={() => refresh.mutate()}>Perbarui</button>}>
      <Table empty="Belum ada data quota. Hubungkan akun Google di Providers, lalu perbarui."
        head={['Grup model', 'Akun', 'Sisa', { label: 'Reset', num: true }, { label: 'Diperiksa', num: true }]}
        rows={q.data?.map((r) => {
          const left = Math.round(r.remaining_fraction * 100)
          const low = left < 15
          return [r.model_group, r.connection,
            <span className="flex items-center gap-3 md:min-w-72">
              <span className="h-2.5 w-40 bg-cream/8 md:w-auto md:flex-1"><span className={`block h-full ${low ? 'bg-danger' : 'bg-signal'}`} style={{ width: `${left}%` }} /></span>
              <span className={`w-10 text-right font-medium tabular-nums ${low ? 'text-danger' : ''}`}>{left}%</span>
            </span>, <When at={r.reset_at} />, <When at={r.polled_at} />]
        })} />
    </Page>
  )
}

export function Users() {
  const users = useGet<User[]>('/users')
  const models = useGet<string[]>('/model-names')
  const [edit, setEdit] = useState<User | 'new' | null>(null)
  const del = useAction((id: number) => api('DELETE', `/users/${id}`))
  const modelList = models.data ?? []
  const prefixPatterns = Array.from(new Set(modelList.map((m) => {
    const i = m.indexOf('/')
    return i > 0 ? `${m.slice(0, i)}/*` : ''
  }).filter(Boolean)))
  const fields: Field[] = [
    { name: 'username', label: 'Username', required: true },
    { name: 'password', label: 'Password', hint: edit === 'new' ? 'Minimal 10 karakter.' : 'Minimal 10 karakter. Kosongkan agar tidak berubah.', type: 'password', required: edit === 'new' },
    { name: 'role', label: 'Role', type: 'select', options: [{ value: 'viewer', label: 'viewer' }, { value: 'admin', label: 'admin' }] },
    {
      name: 'model_ceiling',
      label: 'Batas model untuk viewer',
      type: 'multiselect',
      options: modelList.map((m) => ({ value: m, label: m })),
      quickOptions: prefixPatterns,
      allowCustom: true,
      loading: models.isPending,
      placeholder: 'Cari model atau ketik pola (mis. ant/*)…',
      empty: 'Belum ada model terdaftar.',
      hint: 'Kosongkan untuk mengizinkan semua model. Bisa pilih beberapa atau ketik pola dengan *.',
    },
    { name: 'is_active', label: 'Aktif', type: 'checkbox' },
  ]
  async function save(v: Values) {
    if (edit === 'new') await api('POST', '/users', v)
    else await api('PUT', `/users/${edit!.id}`, v)
    await users.refetch()
  }
  return (
    <Page title="Users" actions={<button className="btn btn-primary" onClick={() => setEdit('new')}>Tambah user</button>}>
      <Table head={['Username', 'Role', 'Batas model', 'Status', { label: 'Tindakan', act: true }]}
        rows={users.data?.map((u) => [u.username, u.role, u.role === 'viewer' ? u.model_ceiling.join(', ') || 'semua' : 'tanpa batas',
          <Status on={u.is_active}>{u.is_active ? 'aktif' : 'nonaktif'}</Status>,
          <Menu label={u.username} items={[
            { label: 'Ubah', run: () => setEdit(u) },
            { label: 'Hapus', confirm: `Hapus user ${u.username}? Semua key miliknya ikut terhapus.`, run: () => del.mutate(u.id) },
          ]} />])} />
      {edit && <FormModal title="User" fields={fields} initial={edit === 'new' ? { is_active: true } : edit} onSubmit={save} onClose={() => setEdit(null)} />}
    </Page>
  )
}

export function Profile() {
  const me = useUser()
  const [open, setOpen] = useState(false)
  return (
    <Page title={me.username} note={me.role === 'admin' ? 'Admin: mengatur provider, rute, user, dan semua key.' : 'Viewer: mengatur key sendiri dan melihat pemakaiannya.'}
      actions={<button className="btn" onClick={() => setOpen(true)}>Ganti password</button>}>
      <p>API key milik Anda ada di halaman <Link to="/" className="link">Endpoint & Keys</Link>.</p>
      {open && <FormModal title="Ganti password" fields={[
        { name: 'current_password', label: 'Password sekarang', type: 'password', required: true },
        { name: 'new_password', label: 'Password baru', hint: 'Minimal 10 karakter.', type: 'password', required: true },
      ]} onSubmit={(v) => api('POST', '/auth/password', v)} onClose={() => setOpen(false)} />}
    </Page>
  )
}

type Line = { time: string; level: string; msg: string; rest: string }

/** Gateway logs are JSON lines; anything else is shown as it came. */
function parseLine(raw: string): Line {
  try {
    const { time, level, msg, ...rest } = JSON.parse(raw)
    return {
      time: time ? new Date(time).toLocaleTimeString('id-ID') : '', level: String(level ?? ''), msg: String(msg ?? ''),
      rest: Object.entries(rest).map(([k, v]) => `${k}=${typeof v === 'string' ? v : JSON.stringify(v)}`).join('  '),
    }
  } catch {
    return { time: '', level: '', msg: raw, rest: '' }
  }
}

export function Logs() {
  const [lines, setLines] = useState<string[]>([])
  const [live, setLive] = useState(false)
  const [paused, setPaused] = useState(false)
  const [queued, setQueued] = useState(0)
  const [level, setLevel] = useState<'all' | 'bad'>('all')
  const [find, setFind] = useState('')
  const pausedRef = useRef(false)
  const bufferRef = useRef<string[]>([])
  pausedRef.current = paused

  useEffect(() => {
    const es = new EventSource('/api/logs/stream')
    es.onopen = () => { setLines([]); bufferRef.current = []; setQueued(0); setLive(true) }
    es.onerror = () => setLive(false)
    es.onmessage = (e) => {
      if (pausedRef.current) {
        bufferRef.current = [...bufferRef.current.slice(-499), e.data]
        setQueued(bufferRef.current.length)
      } else {
        setLines((l) => [...l.slice(-499), e.data])
      }
    }
    return () => es.close()
  }, [])

  const togglePause = () => {
    if (paused) {
      if (bufferRef.current.length) {
        const extra = bufferRef.current
        bufferRef.current = []
        setQueued(0)
        setLines((l) => [...l, ...extra].slice(-500))
      }
      setPaused(false)
    } else {
      setPaused(true)
    }
  }

  const shown = useMemo(() => lines
    .filter((l) => l.toLowerCase().includes(find.toLowerCase())).map(parseLine)
    .filter((l) => level === 'all' || l.level === 'WARN' || l.level === 'ERROR').reverse(), [lines, find, level])
  return (
    <Page title="Logs" note={<Status on={live && !paused}>{!live ? 'Terputus, mencoba lagi…' : paused ? `Dijeda${queued ? ` (${queued} baru)` : ''}` : 'Tersambung, terbaru di atas'}</Status>} actions={<>
      <Segment label="Tingkat" options={[['all', 'Semua'], ['bad', 'Peringatan & error']]} value={level} onChange={setLevel} />
      <input className="input !w-48" aria-label="Cari di log" placeholder="Cari" value={find} onChange={(e) => setFind(e.target.value)} />
      <button type="button" className="btn" onClick={togglePause}>{paused ? (queued ? `Lanjutkan (${queued})` : 'Lanjutkan') : 'Jeda'}</button>
      <button type="button" className="btn" disabled={lines.length === 0 && queued === 0} onClick={() => { setLines([]); bufferRef.current = []; setQueued(0) }}>Bersihkan</button>
    </>}>
      <div className="h-[70dvh] overflow-auto border-t border-line pt-4 font-mono text-[13px] leading-relaxed" tabIndex={0} role="log" aria-live="off" aria-label="Log gateway">
        {shown.length === 0 && <p className="text-muted">Tidak ada baris yang cocok.</p>}
        {shown.map((l, i) => (
          <p key={i} className="py-0.5 break-words">
            <span className="text-muted">{l.time} </span>
            {l.level !== 'INFO' && l.level && <span className={l.level === 'ERROR' || l.level === 'WARN' ? 'text-danger' : 'text-muted'}>{l.level} </span>}
            {l.msg} <span className="text-muted">{l.rest}</span>
          </p>
        ))}
      </div>
    </Page>
  )
}
