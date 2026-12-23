import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { Brand } from '../ui'

export function Login() {
  const [error, setError] = useState('')
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    try {
      await api('POST', '/auth/login', { username: f.get('username'), password: f.get('password') })
      location.reload()
    } catch (err) {
      setError((err as Error).message)
    }
  }
  return (
    <form onSubmit={submit} className="card mx-auto mt-24 w-80 space-y-3">
      <h1><Brand /></h1>
      <p className="text-xs text-muted">One gateway to every intelligence.</p>
      <input className="input" name="username" placeholder="Username" autoComplete="username" required />
      <input className="input" name="password" type="password" placeholder="Password" autoComplete="current-password" required />
      {error && <p className="text-red-400">{error}</p>}
      <button className="btn btn-primary w-full">Masuk</button>
    </form>
  )
}
