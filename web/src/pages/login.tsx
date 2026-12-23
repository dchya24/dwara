import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { Masonry } from '../masonry'
import { ThemeToggle } from '../theme'
import { Labeled } from '../ui'

export function Login() {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    setBusy(true)
    try {
      await api('POST', '/auth/login', { username: f.get('username'), password: f.get('password') })
      location.reload()
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }
  return (
    <main className="grid min-h-dvh grid-rows-[34dvh_1fr] lg:grid-cols-[minmax(0,1fr)_30rem] lg:grid-rows-1">
      <div className="overflow-hidden lg:sticky lg:top-0 lg:h-dvh"><Masonry className="size-full" /></div>
      <form onSubmit={submit} className="relative flex flex-col border-t border-line bg-surface px-6 py-8 sm:px-12 lg:border-t-0 lg:border-l lg:px-14 lg:py-14">
        <div className="absolute top-4 right-4"><ThemeToggle /></div>
        <div className="w-full max-w-md max-lg:mx-auto lg:my-auto">
          <h1 className="wordmark text-6xl leading-none lg:text-7xl">dwara</h1>
          <p className="mt-4 text-lg">One gateway to every intelligence.</p>
          <div className="mt-10 space-y-5 lg:mt-14">
            <Labeled label="Username"><input className="input min-h-12 text-base" name="username" autoComplete="username" autoFocus required /></Labeled>
            <Labeled label="Password"><input className="input min-h-12 text-base" name="password" type="password" autoComplete="current-password" required /></Labeled>
            {error && <p role="alert" className="text-danger">{error}</p>}
            <button className="btn btn-primary min-h-12 w-full text-base" disabled={busy}>Masuk</button>
          </div>
        </div>
      </form>
    </main>
  )
}
