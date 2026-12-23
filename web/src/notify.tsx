import { useEffect, useRef, useSyncExternalStore } from 'react'

type Toast = { id: number; text: string; bad: boolean }
type Ask = { text: string; verb: string; done: (yes: boolean) => void }
let state: { toasts: Toast[]; ask: Ask | null } = { toasts: [], ask: null }
let nextId = 0
const subs = new Set<() => void>()
const set = (s: Partial<typeof state>) => { state = { ...state, ...s }; subs.forEach((f) => f()) }

/** A short message in the corner. Errors stay longer. */
export function toast(text: string, bad = false) {
  const id = nextId++
  set({ toasts: [...state.toasts.filter((t) => t.text !== text), { id, text, bad }].slice(-3) })
  setTimeout(() => set({ toasts: state.toasts.filter((t) => t.id !== id) }), bad ? 8000 : 3500)
}

/** Asks before a destructive action. */
export const ask = (text: string, verb: string) => new Promise<boolean>((resolve) =>
  set({ ask: { text, verb, done: (yes) => { set({ ask: null }); resolve(yes) } } }))

export function Notices() {
  const { toasts, ask: q } = useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f) } }, () => state)
  const box = useRef<HTMLDivElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)
  // Reopening the popover puts it above any dialog opened since.
  useEffect(() => {
    const b = box.current
    if (!b) return
    if (b.matches(':popover-open')) b.hidePopover()
    if (toasts.length) b.showPopover()
  }, [toasts])
  useEffect(() => { if (q && !dialog.current?.open) dialog.current?.showModal() }, [q])
  return (
    <>
      <div ref={box} popover="manual" role="status"
        className="fixed top-auto right-4 bottom-4 left-auto m-0 w-[min(24rem,calc(100vw-2rem))] space-y-2 bg-transparent text-cream">
        {toasts.map((t) => (
          <p key={t.id} className={`toast rounded-md border bg-surface px-4 py-3 break-words ${t.bad ? 'border-danger/60' : 'border-cream/15'}`}>{t.text}</p>
        ))}
      </div>
      {q && (
        <dialog ref={dialog} className="modal !max-w-sm" aria-label={q.text} onCancel={(e) => { e.preventDefault(); q.done(false) }}>
          <p className="mb-5 text-base break-words">{q.text}</p>
          <div className="flex justify-end gap-2">
            <button className="btn" onClick={() => q.done(false)}>Batal</button>
            <button className="btn btn-danger" onClick={() => q.done(true)}>{q.verb}</button>
          </div>
        </dialog>
      )}
    </>
  )
}
