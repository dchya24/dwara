import { useEffect, useState } from 'react'
import { api, useAction, useGet, type Quota, type User } from '../api'
import { useUser } from '../main'
import { Card, Confirm, FormModal, Page, Table, when, type Field, type Values, Status } from '../ui'

export function QuotaPage() {
  const q = useGet<Quota[]>('/quota', 30_000)
  const refresh = useAction(() => api('POST', '/quota/refresh', {}))
  return (
    <Page title="Quota Antigravity" actions={<button className="btn" disabled={refresh.isPending} onClick={() => refresh.mutate()}>Perbarui</button>}>
      <Card>
        <Table head={['Akun', 'Grup model', 'Sisa', 'Reset', 'Diperiksa']}
          rows={(q.data ?? []).map((r) => [r.connection, r.model_group,
            <div className="flex items-center gap-2">
              <div className="h-2 w-32 rounded bg-bg">
                <div className="h-2 rounded bg-signal" style={{ width: `${r.remaining_fraction * 100}%` }} />
              </div>{Math.round(r.remaining_fraction * 100)}%
            </div>, when(r.reset_at), when(r.polled_at)])} />
      </Card>
    </Page>
  )
}

export function Users() {
  const users = useGet<User[]>('/users')
  const [edit, setEdit] = useState<User | 'new' | null>(null)
  const del = useAction((id: number) => api('DELETE', `/users/${id}`))
  const fields: Field[] = [
    { name: 'username', label: 'Username', required: true },
    { name: 'password', label: 'Password (min. 10 karakter; kosong = tidak diubah)', type: 'password', required: edit === 'new' },
    { name: 'role', label: 'Role', type: 'select', options: [{ value: 'viewer', label: 'viewer' }, { value: 'admin', label: 'admin' }] },
    { name: 'model_ceiling', label: 'Batas model viewer (satu per baris; kosong = semua)', type: 'lines' },
    { name: 'is_active', label: 'Aktif', type: 'checkbox' },
  ]
  async function save(v: Values) {
    if (edit === 'new') await api('POST', '/users', v)
    else await api('PUT', `/users/${edit!.id}`, v)
    await users.refetch()
  }
  return (
    <Page title="Users" actions={<button className="btn btn-primary" onClick={() => setEdit('new')}>Tambah user</button>}>
      <Card>
        <Table head={['Username', 'Role', 'Batas model', 'Status', '']}
          rows={(users.data ?? []).map((u) => [u.username, u.role, u.role === 'viewer' ? u.model_ceiling.join(', ') || 'semua' : '—', <Status on={u.is_active}>{u.is_active ? 'aktif' : 'nonaktif'}</Status>,
            <div className="flex justify-end gap-1">
              <button className="btn" onClick={() => setEdit(u)}>Ubah</button>
              <Confirm what={u.username} onYes={() => del.mutate(u.id)} />
            </div>])} />
      </Card>
      {edit && <FormModal title="User" fields={fields} initial={edit === 'new' ? { is_active: true } : edit} onSubmit={save} onClose={() => setEdit(null)} />}
    </Page>
  )
}

export function Profile() {
  const me = useUser()
  const [open, setOpen] = useState(false)
  return (
    <Page title="Profile">
      <Card>
        <p className="mb-2">{me.username} · {me.role}</p>
        <button className="btn" onClick={() => setOpen(true)}>Ganti password</button>
        <p className="mt-2 text-muted">API key milik Anda ada di halaman Endpoint & Keys.</p>
      </Card>
      {open && <FormModal title="Ganti password" fields={[
        { name: 'current_password', label: 'Password sekarang', type: 'password', required: true },
        { name: 'new_password', label: 'Password baru (min. 10 karakter)', type: 'password', required: true },
      ]} onSubmit={(v) => api('POST', '/auth/password', v)} onClose={() => setOpen(false)} />}
    </Page>
  )
}

export function Logs() {
  const [lines, setLines] = useState<string[]>([])
  useEffect(() => {
    const es = new EventSource('/api/logs/stream')
    es.onopen = () => setLines([])
    es.onmessage = (e) => setLines((l) => [...l.slice(-499), e.data])
    return () => es.close()
  }, [])
  return (
    <Page title="Logs">
      <pre className="card h-[70vh] overflow-auto whitespace-pre-wrap break-all text-xs">{[...lines].reverse().join('\n')}</pre>
    </Page>
  )
}
