import {
  ArrowRight, CalendarDays, Check, ChevronRight, CircleAlert, Clock3, Globe2,
  MapPin, Monitor, Ticket,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { formatMoney, showDate, showTime } from './api'
import type { Locale } from './api'
import { messages } from './i18n'
import SeatMap from './SeatMap'
import { useBooking } from './useBooking'

function initialLocale(): Locale {
  return new URLSearchParams(window.location.search).get('lang') === 'tr' ? 'tr' : 'en'
}

export default function App() {
  const [locale, setLocale] = useState<Locale>(initialLocale)
  const copy = messages[locale]
  const booking = useBooking()
  const { board, hold, session, selectedSeats, seconds, busy, issue } = booking
  const show = booking.showings.find((item) => item.id === booking.showId)
  const currentStep = hold?.state === 'confirmed' ? 2 : hold?.state === 'held' ? 1 : 0
  const chosen = hold?.seatIds ?? session?.seatIds ?? selectedSeats.map((seat) => seat.id)
  const total = hold?.total ?? selectedSeats.reduce((sum, seat) => sum + seat.price, 0)
  const countdown = `${String(Math.floor(seconds / 60)).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}`

  useEffect(() => {
    document.documentElement.lang = locale
    document.title = locale === 'tr' ? 'SeatHold — Sinema rezervasyonu' : 'SeatHold — Cinema booking'
    const url = new URL(window.location.href)
    if (locale === 'tr') url.searchParams.set('lang', 'tr')
    else url.searchParams.delete('lang')
    window.history.replaceState(null, '', url)
  }, [locale])

  return (
    <>
      <a className="skip" href="#seat-map">{copy.skip}</a>
      <header className="topbar">
        <div className="shell topbar-inner">
          <a className="brand" href={locale === 'tr' ? '/?lang=tr' : '/'}>
            <img src="/mark.svg" width="37" height="37" alt="" />
            <span>Seat<strong>Hold</strong></span>
          </a>
          <div className="topbar-actions">
            <span className="demo"><span aria-hidden="true" />{copy.demo}</span>
            <div className="language" role="group" aria-label="Language / Dil">
              <Globe2 size={16} aria-hidden="true" />
              <button type="button" lang="en" aria-label="English" aria-pressed={locale === 'en'} onClick={() => setLocale('en')}>EN</button>
              <button type="button" lang="tr" aria-label="Türkçe" aria-pressed={locale === 'tr'} onClick={() => setLocale('tr')}>TR</button>
            </div>
          </div>
        </div>
      </header>

      <main className="shell">
        <section className="intro" aria-labelledby="page-title">
          <div>
            <p className="location"><MapPin size={15} aria-hidden="true" />{copy.location}</p>
            <h1 id="page-title">{copy.title}</h1>
            <p className="intro-copy">{copy.intro}</p>
          </div>
          <ol className="steps" aria-label={copy.progress}>
            {[copy.stepSeats, copy.stepHold, copy.stepConfirm].map((step, index) => (
              <li key={index} aria-current={currentStep === index ? 'step' : undefined} data-past={currentStep > index}>
                {index > 0 && <ChevronRight size={14} aria-hidden="true" />}
                <span>{step}</span>
              </li>
            ))}
          </ol>
        </section>

        <div className="booking-layout">
          <section className="panel room" id="seat-map" aria-labelledby="map-title" tabIndex={-1}>
            <div className="room-header">
              <div className="panel-title"><Monitor size={20} aria-hidden="true" /><h2 id="map-title">{copy.seats}</h2></div>
              <span className="status" data-connection={booking.connection}><i aria-hidden="true" />{copy[booking.connection]}</span>
            </div>
            <div className="showings" role="group" aria-label={copy.showing}>
              <span className="schedule-caption"><CalendarDays size={16} aria-hidden="true" />{copy.showing}</span>
              <div className="show-times">
                {booking.showings.map((item) => (
                  <button key={item.id} type="button" aria-pressed={booking.showId === item.id}
                    disabled={!!session && booking.showId !== item.id} onClick={() => booking.pickShow(item.id)}>
                    <span>{showDate(item, locale)}</span>
                    <strong>{showTime(item, locale)}</strong>
                  </button>
                ))}
              </div>
              {show && <span className="room-number">{copy.room} {show.auditorium}</span>}
            </div>

            {board ? (
              <>
                {booking.loadFailed && <p className="map-notice" role="status">{copy.boardError} <button type="button" onClick={booking.retryBoard}>{copy.retry}</button></p>}
                <SeatMap key={board.showing.id} seats={board.seats}
                  selected={!hold || hold.state === 'held' ? chosen : []} copy={copy} locale={locale}
                  locked={!!session} onSelect={booking.toggleSeat} />
                {board.seats.every((seat) => seat.state === 'booked') && <p className="map-notice" role="status">{copy.soldOut}</p>}
              </>
            ) : (
              <div className="map-placeholder" role="status">
                {booking.loadFailed ? (
                  <><CircleAlert aria-hidden="true" /><p>{copy.boardError}</p><button type="button" onClick={booking.retryBoard}>{copy.retry}</button></>
                ) : <p>{copy.loading}</p>}
              </div>
            )}
          </section>

          <section className="panel summary" aria-labelledby="summary-title">
            <div className="film">
              <img src="/media/tidal-hours.webp" width="96" height="134" alt="" />
              <div>
                <div className="film-meta">{copy.filmMeta}</div>
                <p className="film-title">{copy.film}</p>
                {show && (
                  <p className="film-show"><CalendarDays size={15} aria-hidden="true" />
                    <time dateTime={show.startsAt}>{showDate(show, locale)} · {showTime(show, locale)}</time>
                  </p>
                )}
              </div>
            </div>
            <div className="ticket">
              <div className="panel-title"><Ticket size={21} aria-hidden="true" /><h2 id="summary-title">{copy.summary}</h2></div>
              <div className="ticket-states" aria-live="polite">
                {hold?.state === 'held' && (
                  <div className="hold-banner">
                    <Clock3 size={20} aria-hidden="true" />
                    <div><strong>{copy.locked}</strong><p>{copy.left}</p></div>
                    <span className="countdown" role="timer" aria-live="off">{countdown}</span>
                  </div>
                )}
                {hold?.state === 'confirmed' && (
                  <div className="receipt">
                    <strong><Check size={18} aria-hidden="true" />{copy.confirmed}</strong>
                    <span>{copy.reference}</span>
                    <code>{hold.reference}</code>
                  </div>
                )}
                {(hold?.state === 'expired' || hold?.state === 'released') && (
                  <p className="ticket-alert"><CircleAlert size={17} aria-hidden="true" />{copy[hold.state]}</p>
                )}
              </div>
              <div className="seat-selection">
                <span>{copy.seatSelection}</span>
                {chosen.length ? (
                  <ul aria-label={copy.seatSelection}>{chosen.map((id) => <li key={id}>{id}</li>)}</ul>
                ) : <p>{copy.choose}</p>}
              </div>
              {booking.selectionLost && !issue && <p className="ticket-alert" role="status">{copy.selectionLost}</p>}
              <div className="total"><span>{copy.total}</span><strong>{formatMoney(total, locale)}</strong></div>
              {issue && <p className="ticket-alert" role="alert"><CircleAlert size={16} aria-hidden="true" />{copy[issue]}</p>}
              <div className="actions">
                {!session && <button className="primary" type="button" disabled={!chosen.length || busy || booking.loadFailed} onClick={booking.reserve}>
                  {copy.hold}<ArrowRight size={18} aria-hidden="true" />
                </button>}
                {session && !hold && <button type="button" className="primary" disabled={busy} onClick={() => booking.act('reserve')}>
                  {busy ? copy.processing : copy.retry}<ArrowRight size={18} aria-hidden="true" />
                </button>}
                {hold?.state === 'held' && (
                  <>
                    <button className="primary" type="button" disabled={busy} onClick={() => booking.act(seconds ? 'checkout' : 'read')}>
                      {busy ? copy.processing : seconds ? copy.confirm : copy.verify}<ArrowRight size={18} aria-hidden="true" />
                    </button>
                    <button className="secondary" type="button" disabled={busy} onClick={() => booking.act('release')}>{copy.release}</button>
                  </>
                )}
                {(hold?.state === 'expired' || hold?.state === 'released' || hold?.state === 'confirmed') && (
                  <button className="primary" type="button" onClick={booking.startAgain}>
                    {hold.state === 'confirmed' ? copy.bookMore : copy.startAgain}<ArrowRight size={18} aria-hidden="true" />
                  </button>
                )}
              </div>
              <p className="disclaimer">{copy.noPayment}</p>
            </div>
          </section>
        </div>
      </main>

      <footer className="shell page-footer"><span>Meridian Cinema</span><span>{copy.timeZone}</span></footer>
    </>
  )
}
