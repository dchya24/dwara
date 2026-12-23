import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from './api.gen'

type S = components['schemas']
export type User = S['User']
export type ApiKey = S['ApiKey']
export type Provider = S['Provider']
export type Connection = S['Connection']
export type Model = S['Model']
export type Alias = S['Alias']
export type Combo = S['Combo']
export type UsageTotals = S['UsageTotals']
export type UsageEvent = S['UsageEvent']
export type Price = S['Price']
export type Quota = S['Quota']
export type Session = S['Session']
export type TestResult = S['TestResult']

let csrf = ''
export const setCsrf = (t: string) => { csrf = t }

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch('/api' + path, {
    method,
    headers: {
      ...(method !== 'GET' && { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, data.error ?? res.statusText)
  return data as T
}

export const useGet = <T,>(path: string, refetch?: number) =>
  useQuery({ queryKey: [path], queryFn: () => api<T>('GET', path), refetchInterval: refetch })

/** A mutation that refreshes all queries and alerts on failure. */
export function useAction<V = void, R = unknown>(fn: (v: V) => Promise<R>, done?: (r: R) => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: (r) => { void qc.invalidateQueries(); done?.(r) },
    onError: (e) => alert(e.message),
  })
}
