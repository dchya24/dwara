import { useState } from 'react'
import { api, useAction, useGet, type ApiKey, type User } from '../api'
import { useUser } from '../main'
import { Card, Confirm, FormModal, Modal, Page, Table, when, type Field, type Values, Status } from '../ui'

export function Keys() {
  const me = useUser()
  const admin = me.role === 'admin'
  const keys = useGet<ApiKey[]>('/keys')
  const models = useGet<string[]>('/model-names')
  const users = useGet<User[]>(admin ? '/users' : '/model-names')
  const [edit, setEdit] = useState<ApiKey | 'new' | null>(null)
  const [created, setCreated] = useState('')
  const remove = useAction((id: number) => api('DELETE', `/keys/${id}`))
  const origin = location.origin

  const fields: Field[] = [
    { name: 'name', label: 'Nama', required: true },
    { name: 'models', label: `Model yang diizinkan (satu per baris, boleh *; kosong = semua). Tersedia: ${models.data?.slice(0, 12).join(', ') || '-'}`, type: 'lines' },
    { name: 'record_details', label: 'Simpan isi request/response (7 hari)', type: 'checkbox' },
    { name: 'expires_at', label: 'Kedaluwarsa (opsional)', type: 'datetime-local' },
    ...(edit === 'new' && admin ? [{ name: 'user_id', label: 'Pemilik', type: 'select' as const, options: [{ value: String(me.id), label: me.username }, ...((users.data as User[] | undefined) ?? []).filter((u) => u.id !== me.id).map((u) => ({ value: String(u.id), label: u.username }))] }] : []),
    ...(edit !== 'new' ? [{ name: 'is_active', label: 'Aktif', type: 'checkbox' as const }] : []),
  ]

  async function save(v: Values) {
    const body = { ...v, expires_at: v.expires_at ? new Date(v.expires_at).toISOString() : undefined, user_id: v.user_id ? Number(v.user_id) : undefined }
    if (edit === 'new') setCreated((await api<{ key: string }>('POST', '/keys', body)).key)
    else await api('PUT', `/keys/${(edit as ApiKey).id}`, body)
    await keys.refetch()
  }

  const initial = edit && edit !== 'new'
    ? { ...edit, expires_at: edit.expires_at.startsWith('0001') ? '' : toLocal(edit.expires_at) }
    : undefined

  return (
    <Page title="Endpoint & Keys" actions={<button className="btn btn-primary" onClick={() => setEdit('new')}>Buat key</button>}>
      <Card title="Cara pakai">
        <pre className="overflow-x-auto whitespace-pre text-xs">{`Base URL OpenAI : ${origin}/v1

curl ${origin}/v1/chat/completions -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \\
  -d '{"model":"${models.data?.[0] ?? 'prefix/model'}","messages":[{"role":"user","content":"halo"}]}'

# Claude Code
ANTHROPIC_BASE_URL=${origin} ANTHROPIC_AUTH_TOKEN=$KEY claude

# Codex CLI (~/.codex/config.toml)
[model_providers.dwara]
name = "dwara"
base_url = "${origin}/v1"
env_key = "DWARA_KEY"
wire_api = "responses"`}</pre>
      </Card>
      <Card>
        <Table head={['Nama', 'Key', 'Model', 'Terakhir dipakai', 'Status', '']}
          rows={(keys.data ?? []).map((k) => [
            k.name, <code>{k.key_prefix}…</code>, k.models.join(', ') || 'semua', when(k.last_used_at), <Status on={k.is_active}>{k.is_active ? 'aktif' : 'nonaktif'}</Status>,
            <div className="flex justify-end gap-1">
              <button className="btn" onClick={() => setEdit(k)}>Ubah</button>
              <Confirm label="Cabut" what={k.name} onYes={() => remove.mutate(k.id)} />
            </div>,
          ])} />
      </Card>
      {edit && <FormModal title={edit === 'new' ? 'Buat API key' : 'Ubah key'} fields={fields} initial={initial} onSubmit={save} onClose={() => setEdit(null)} />}
      {created && (
        <Modal title="Key baru" onClose={() => setCreated('')}>
          <p className="mb-2">Salin sekarang, key ini tidak akan ditampilkan lagi.</p>
          <code className="block break-all rounded bg-bg p-2">{created}</code>
          <div className="mt-3 flex justify-end gap-2">
            <button className="btn" onClick={() => navigator.clipboard?.writeText(created)}>Salin</button>
            <button className="btn btn-primary" onClick={() => setCreated('')}>Selesai</button>
          </div>
        </Modal>
      )}
    </Page>
  )
}

function toLocal(iso: string) {
  const d = new Date(iso)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}
