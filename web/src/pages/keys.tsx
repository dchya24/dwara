import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { api, useAction, useGet, type ApiKey, type Provider, type User } from '../api'
import { Gate } from '../gate'
import { useUser } from '../main'
import { copy, FormModal, matchesPattern, Menu, Modal, Section, Segment, Status, Table, When, type Field, type Values } from '../ui'

export function Keys() {
  const me = useUser()
  const admin = me.role === 'admin'
  const keys = useGet<ApiKey[]>('/keys')
  const models = useGet<string[]>('/model-names')
  const users = useGet<User[]>(admin ? '/users' : '/model-names')
  const providers = useGet<Provider[]>(admin ? '/providers' : '/model-names')
  const [edit, setEdit] = useState<ApiKey | 'new' | null>(null)
  const [created, setCreated] = useState('')
  const remove = useAction((id: number) => api('DELETE', `/keys/${id}`))
  const origin = location.origin

  const modelList = models.data ?? []
  const prefixPatterns = Array.from(new Set(modelList.map((m) => {
    const i = m.indexOf('/')
    return i > 0 ? `${m.slice(0, i)}/*` : ''
  }).filter(Boolean))).filter((p) => admin || me.model_ceiling.length === 0 || me.model_ceiling.some((c) => matchesPattern(c, p)))

  const fields: Field[] = [
    { name: 'name', label: 'Nama', required: true },
    {
      name: 'models',
      label: 'Model yang diizinkan',
      type: 'multiselect',
      options: modelList.map((m) => ({ value: m, label: m })),
      quickOptions: prefixPatterns,
      allowCustom: true,
      loading: models.isPending,
      placeholder: 'Cari model atau ketik pola (mis. ant/*)…',
      empty: 'Belum ada model terdaftar.',
      hint: 'Kosongkan untuk mengizinkan semua model. Bisa pilih beberapa atau ketik pola dengan *.',
    },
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
    <div className="space-y-16">
      <header className="flex flex-wrap items-end justify-between gap-x-8 gap-y-5">
        <div className="min-w-0">
          <h1 className="font-mono text-xl break-all sm:text-3xl lg:text-4xl">{origin}/v1</h1>
          <p className="mt-2 text-base text-muted">Satu alamat untuk semua model. Klien Anthropic memakainya tanpa /v1.</p>
        </div>
        <div className="flex gap-2">
          <button className="btn" onClick={() => copy(`${origin}/v1`)}>Salin URL</button>
          <button className="btn btn-primary" onClick={() => setEdit('new')}>Buat key</button>
        </div>
      </header>
      {admin && providers.data && keys.data && ((providers.data as Provider[]).length === 0 || keys.data.length === 0) && (
        <ol className="grid gap-3 md:grid-cols-3">
          {[
            { done: (providers.data as Provider[]).length > 0, title: '1. Tambah provider', body: 'Hubungkan OpenAI, Anthropic, atau Antigravity.', action: <Link to="/providers" className="link">Buka Providers</Link> },
            { done: keys.data.length > 0, title: '2. Buat API key', body: 'Key dipakai klien sebagai Bearer token atau x-api-key.', action: <button type="button" className="link" onClick={() => setEdit('new')}>Buat key</button> },
            { done: keys.data.some((k) => !k.last_used_at.startsWith('0001')), title: '3. Kirim request', body: 'Uji endpoint pakai contoh curl, Claude Code, atau Codex CLI.', action: <a href="#sambungkan-klien" className="link">Lihat contoh</a> },
          ].map((s) => (
            <li key={s.title} className="flex flex-col justify-between gap-3 rounded-md border border-line bg-surface p-4">
              <div>
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium">{s.title}</span>
                  <Status on={s.done}>{s.done ? 'selesai' : 'belum'}</Status>
                </div>
                <p className="mt-1.5 text-muted">{s.body}</p>
              </div>
              {!s.done && <div>{s.action}</div>}
            </li>
          ))}
        </ol>
      )}
      <Gate keys={keys.data} admin={admin} />
      <Section title="API key">
        <Table empty="Belum ada key. Buat satu untuk mulai mengirim request."
          head={['Nama', 'Key', 'Model', 'Terakhir dipakai', 'Status', { label: 'Tindakan', act: true }]}
          rows={keys.data?.map((k) => [
            k.name, <code>{k.key_prefix}…</code>, k.models.join(', ') || 'semua', <When at={k.last_used_at} />,
            <Status on={k.is_active}>{k.is_active ? 'aktif' : 'nonaktif'}</Status>,
            <Menu label={k.name} items={[
              { label: 'Ubah', run: () => setEdit(k) },
              { label: 'Cabut', confirm: `Cabut key ${k.name}? Klien yang memakainya langsung ditolak.`, run: () => remove.mutate(k.id) },
            ]} />,
          ])} />
      </Section>
      <Connect origin={origin} model={models.data?.[0] ?? 'prefix/model'} />
      {edit && <FormModal title={edit === 'new' ? 'Buat API key' : 'Ubah key'} fields={fields} initial={initial} onSubmit={save} onClose={() => setEdit(null)} />}
      {created && (
        <Modal title="Key baru" sticky onClose={() => setCreated('')}>
          <p className="mb-3">Salin sekarang. Key ini tidak akan ditampilkan lagi.</p>
          <code className="code block break-all">{created}</code>
          <div className="mt-5 flex justify-end gap-2">
            <button className="btn" onClick={() => setCreated('')}>Selesai</button>
            <button className="btn btn-primary" onClick={() => copy(created)}>Salin key</button>
          </div>
        </Modal>
      )}
    </div>
  )
}

const clients = [['curl', 'curl'], ['claude', 'Claude Code'], ['codex', 'Codex CLI']] as const

function Connect({ origin, model }: { origin: string; model: string }) {
  const [client, setClient] = useState<(typeof clients)[number][0]>('curl')
  const snippet = {
    curl: `curl ${origin}/v1/chat/completions \\
  -H "Authorization: Bearer $KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"${model}","messages":[{"role":"user","content":"halo"}]}'`,
    claude: `ANTHROPIC_BASE_URL=${origin} ANTHROPIC_AUTH_TOKEN=$KEY claude`,
    codex: `# ~/.codex/config.toml
[model_providers.dwara]
name = "dwara"
base_url = "${origin}/v1"
env_key = "DWARA_KEY"
wire_api = "responses"`,
  }[client]
  return (
    <div id="sambungkan-klien">
      <Section title="Sambungkan klien" actions={<button className="btn" onClick={() => copy(snippet)}>Salin contoh</button>}>
        <Segment label="Contoh untuk klien" options={clients} value={client} onChange={setClient} />
        <pre className="code mt-2 md:min-h-40">{snippet}</pre>
      </Section>
    </div>
  )
}

function toLocal(iso: string) {
  const d = new Date(iso)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}
