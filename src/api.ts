export type Locale = 'en' | 'tr'
export type SeatState = 'available' | 'held' | 'booked'
export type HoldState = 'held' | 'released' | 'expired' | 'confirmed'

export interface Showing {
  id: string
  startsAt: string
  auditorium: string
}

export interface Seat {
  id: string
  row: string
  number: number
  price: number
  accessible: boolean
  state: SeatState
}

export interface Board {
  showing: Showing
  seats: Seat[]
  revision: number
}

export interface Hold {
  showId: string
  seatIds: string[]
  total: number
  expiresAt: string
  serverNow: string
  state: HoldState
  reference?: string
}

export interface Session {
  showId: string
  token: string
  seatIds: string[]
}

export class APIError extends Error {
  constructor(readonly code: string, readonly status: number) {
    super(code)
  }
}

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const response = await fetch(path, options)
  if (!response.ok) {
    const body = await response.json().catch(() => ({ error: 'service_unavailable' })) as { error?: string }
    throw new APIError(body.error ?? 'service_unavailable', response.status)
  }
  return response.json() as Promise<T>
}

export const showPath = (id: string) => `/api/shows/${encodeURIComponent(id)}`

const sessionKey = 'seathold.reservation'

export function readSession(): Session | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(sessionKey) ?? 'null') as Partial<Session> | null
    if (!value || typeof value.showId !== 'string' || typeof value.token !== 'string' ||
      !/^[0-9a-f]{64}$/.test(value.token) || !Array.isArray(value.seatIds) ||
      value.seatIds.length === 0 || !value.seatIds.every((id) => typeof id === 'string')) return null
    return value as Session
  } catch {
    return null
  }
}

export function saveSession(session: Session | null) {
  try {
    if (session) sessionStorage.setItem(sessionKey, JSON.stringify(session))
    else sessionStorage.removeItem(sessionKey)
  } catch {
    // The in-memory reservation remains available on this page.
  }
}

export function createSession(showId: string, seatIds: string[]): Session {
  const bytes = crypto.getRandomValues(new Uint8Array(32))
  const token = Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('')
  return { showId, seatIds, token }
}

export function holdRequest(session: Session, action: 'reserve' | 'read' | 'checkout' | 'release') {
  const path = `${showPath(session.showId)}/${action === 'checkout' ? 'checkout' : 'hold'}`
  const headers: Record<string, string> = { Authorization: `Bearer ${session.token}` }
  if (action === 'reserve') headers['Content-Type'] = 'application/json'
  return request<Hold>(path, {
    method: action === 'read' ? 'GET' : action === 'release' ? 'DELETE' : 'POST',
    headers,
    body: action === 'reserve' ? JSON.stringify({ seatIds: session.seatIds }) : undefined,
    signal: AbortSignal.timeout(8000),
  })
}

export function formatMoney(minor: number, language: Locale) {
  return new Intl.NumberFormat(language === 'tr' ? 'tr-TR' : 'en-GB', {
    style: 'currency', currency: 'TRY', maximumFractionDigits: 2, minimumFractionDigits: 0,
  }).format(minor / 100)
}

export function showDate(show: Showing, language: Locale) {
  const options: Intl.DateTimeFormatOptions = { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'Europe/Istanbul' }
  return new Intl.DateTimeFormat(language === 'tr' ? 'tr-TR' : 'en-GB', options).format(new Date(show.startsAt))
}

export function showTime(show: Showing, language: Locale) {
  return new Intl.DateTimeFormat(language === 'tr' ? 'tr-TR' : 'en-GB', {
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'Europe/Istanbul',
  }).format(new Date(show.startsAt))
}
