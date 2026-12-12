import { useCallback, useEffect, useRef, useState } from 'react'
import { APIError, createSession, holdRequest, readSession, request, saveSession, showPath } from './api'
import type { Board, Hold, Session, Showing } from './api'

type Action = 'reserve' | 'read' | 'checkout' | 'release'
type Issue = 'invalid' | 'occupied' | 'network' | 'canceled' | 'maxSeats'

function issueFor(error: unknown): Issue {
  if (error instanceof APIError) {
    if (error.code === 'seats_unavailable') return 'occupied'
    if (error.code === 'hold_closed') return 'canceled'
    if (error.status < 500) return 'invalid'
  }
  return 'network'
}

export function useBooking() {
  const [session, setSession] = useState(readSession)
  const [showId, setShowId] = useState(session?.showId ?? '')
  const [showings, setShowings] = useState<Showing[]>([])
  const [board, setBoard] = useState<Board | null>(null)
  const [selection, setSelection] = useState<string[]>([])
  const [hold, setHold] = useState<Hold | null>(null)
  const [busy, setBusy] = useState(false)
  const [issue, setIssue] = useState<Issue | null>(null)
  const [loadFailed, setLoadFailed] = useState(false)
  const [connection, setConnection] = useState<'updating' | 'live' | 'polling'>('updating')
  const [retry, setRetry] = useState(0)
  const [deadline, setDeadline] = useState(0)
  const [seconds, setSeconds] = useState(0)
  const requestActive = useRef(false)
  const expireChecked = useRef('')
  const refreshBoard = useRef(() => {})

  const visibleBoard = board?.showing.id === showId ? board : null
  const selectedSeats = visibleBoard?.seats.filter((seat) => selection.includes(seat.id) && seat.state === 'available') ?? []

  useEffect(() => {
    const controller = new AbortController()
    request<Showing[]>('/api/shows', { signal: controller.signal }).then((items) => {
      setShowings(items)
      setShowId((previous) => items.some((item) => item.id === previous) ? previous : items[0]?.id ?? '')
    }).catch(() => {
      if (!controller.signal.aborted) setLoadFailed(true)
    })
    return () => controller.abort()
  }, [retry])

  useEffect(() => {
    if (!showId) return
    let controller: AbortController | undefined
    const load = () => {
      controller?.abort()
      const next = new AbortController()
      controller = next
      request<Board>(showPath(showId), { signal: AbortSignal.any([next.signal, AbortSignal.timeout(8000)]) })
        .then((value) => {
          if (next.signal.aborted) return
          setLoadFailed(false)
          setBoard(value)
        })
        .catch(() => {
          if (!next.signal.aborted) setLoadFailed(true)
        })
    }

    refreshBoard.current = load
    load()
    setConnection('updating')
    const source = new EventSource(`${showPath(showId)}/events`)
    source.onopen = () => setConnection('live')
    source.onerror = () => setConnection('polling')
    source.addEventListener('inventory', load)
    const timer = window.setInterval(load, 10_000)
    return () => {
      refreshBoard.current = () => {}
      controller?.abort()
      source.close()
      window.clearInterval(timer)
    }
  }, [showId, retry])

  const perform = useCallback(async (target: Session, action: Action) => {
    if (requestActive.current) return
    requestActive.current = true
    setBusy(true)
    setIssue(null)
    try {
      let result: Hold
      try {
        result = await holdRequest(target, action)
      } catch (error) {
        if (!(error instanceof APIError && error.code === 'hold_closed')) throw error
        result = await holdRequest(target, 'read')
      }

      setHold(result)
      if (result.state === 'held') {
        const remaining = Math.max(0, Date.parse(result.expiresAt) - Date.parse(result.serverNow))
        setDeadline(performance.now() + remaining)
        setSeconds(Math.ceil(remaining / 1000))
      } else {
        setDeadline(0)
        setSeconds(0)
      }
      refreshBoard.current()
    } catch (error) {
      setIssue(issueFor(error))
      if (action === 'reserve' && error instanceof APIError && error.status < 500) {
        saveSession(null)
        setSession(null)
        refreshBoard.current()
      }
    } finally {
      requestActive.current = false
      setBusy(false)
    }
  }, [])

  useEffect(() => {
    const saved = readSession()
    if (saved) void perform(saved, 'reserve')
  }, [perform])

  useEffect(() => {
    if (!deadline) return
    const tick = () => setSeconds(Math.max(0, Math.ceil((deadline - performance.now()) / 1000)))
    const timer = window.setInterval(tick, 250)
    return () => window.clearInterval(timer)
  }, [deadline])

  useEffect(() => {
    if (!session || hold?.state !== 'held' || seconds > 0 || busy || expireChecked.current === hold.expiresAt) return
    expireChecked.current = hold.expiresAt
    void perform(session, 'read')
  }, [session, seconds, hold, busy, perform])

  function pickShow(id: string) {
    if (session || id === showId) return
    setSelection([])
    setIssue(null)
    setLoadFailed(false)
    setShowId(id)
  }

  function toggleSeat(id: string) {
    if (session || !visibleBoard?.seats.some((seat) => seat.id === id && seat.state === 'available')) return
    const current = selectedSeats.map((seat) => seat.id)
    if (!current.includes(id) && current.length >= 6) {
      setIssue('maxSeats')
      return
    }
    setIssue(null)
    setSelection(current.includes(id) ? current.filter((seat) => seat !== id) : [...current, id])
  }

  function reserve() {
    if (!showId || selectedSeats.length === 0 || session || requestActive.current) return
    const target = createSession(showId, selectedSeats.map((seat) => seat.id))
    setSession(target)
    saveSession(target)
    void perform(target, 'reserve')
  }

  function startAgain() {
    if (requestActive.current) return
    saveSession(null)
    setSession(null)
    setHold(null)
    setSelection([])
    setIssue(null)
    refreshBoard.current()
  }

  return {
    showings,
    showId,
    board: visibleBoard,
    selectedSeats,
    selectionLost: !session && selectedSeats.length < selection.length,
    session,
    hold,
    seconds,
    busy,
    issue,
    loadFailed,
    connection,
    pickShow,
    toggleSeat,
    reserve,
    startAgain,
    retryBoard: () => {
      setLoadFailed(false)
      setRetry((count) => count + 1)
    },
    act: (action: Action) => {
      if (session) void perform(session, action)
    },
  }
}
