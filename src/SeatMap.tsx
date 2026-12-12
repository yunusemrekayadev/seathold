import { Accessibility, Armchair } from 'lucide-react'
import { useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { formatMoney } from './api'
import type { Locale, Seat } from './api'
import type { Copy } from './i18n'

interface Props {
  seats: Seat[]
  selected: string[]
  locked: boolean
  copy: Copy
  locale: Locale
  onSelect: (id: string) => void
}

export default function SeatMap({ seats, selected, locked, copy, locale, onSelect }: Props) {
  const [focused, setFocused] = useState(seats[0]?.id)
  const buttons = useRef(new Map<string, HTMLButtonElement>())
  const rows = [...new Set(seats.map((seat) => seat.row))]
  const active = seats.some((seat) => seat.id === focused) ? focused : seats[0]?.id
  const seatState = (seat: Seat) => selected.includes(seat.id) ? 'selected' : seat.state

  function move(event: KeyboardEvent<HTMLButtonElement>, seat: Seat) {
    let row = seat.row
    let number = seat.number
    const rowIndex = rows.indexOf(row)
    switch (event.key) {
    case 'ArrowUp': row = rows[rowIndex - 1] ?? row; break
    case 'ArrowDown': row = rows[rowIndex + 1] ?? row; break
    case 'ArrowLeft': number -= 1; break
    case 'ArrowRight': number += 1; break
    case 'Home': number = 1; break
    case 'End': number = 12; break
    default: return
    }
    event.preventDefault()
    buttons.current.get(`${row}${number}`)?.focus()
  }

  return (
    <>
      <div className="auditorium-scroll">
        <div className="auditorium" role="group" aria-label={copy.seats} aria-describedby="seat-navigation">
          <div className="screen-graphic"><span>{copy.screen}</span></div>
          <div className="seat-layout">
            {rows.map((row) => (
              <div className="seat-row" key={row} role="group" aria-label={`${copy.row} ${row}`}>
                <span className="row-label" aria-hidden="true">{row}</span>
                {[1, 4, 10].map((start, group) => (
                  <div className="seat-section" key={start}>
                    {seats.filter((seat) => seat.row === row && seat.number >= start && seat.number < ([4, 10, 13][group] ?? 13)).map((seat) => {
                      const state = seatState(seat)
                      const disabled = locked || seat.state !== 'available'
                      const label = [
                        `${copy.seat} ${seat.id}`, copy[state],
                        seat.accessible ? copy.companion : '',
                        formatMoney(seat.price, locale),
                      ].filter(Boolean).join(', ')
                      return (
                        <button
                          className="seat"
                          key={seat.id}
                          type="button"
                          data-seat={seat.id}
                          data-state={state}
                          aria-label={label}
                          aria-pressed={state === 'selected'}
                          aria-disabled={disabled}
                          title={label}
                          tabIndex={active === seat.id ? 0 : -1}
                          ref={(button) => {
                            if (button) buttons.current.set(seat.id, button)
                            else buttons.current.delete(seat.id)
                          }}
                          onFocus={() => setFocused(seat.id)}
                          onKeyDown={(event) => move(event, seat)}
                          onClick={() => { if (!disabled) onSelect(seat.id) }}
                        >
                          {seat.accessible ? <Accessibility size={15} aria-hidden="true" /> : seat.number}
                        </button>
                      )
                    })}
                  </div>
                ))}
                <span className="row-label" aria-hidden="true">{row}</span>
              </div>
            ))}
          </div>
        </div>
      </div>
      <p id="seat-navigation" className="sr-only">{copy.rowsHint}</p>
      <ul className="legend" aria-label={copy.seats}>
        {(['available', 'selected', 'held', 'booked'] as const).map((state) => (
          <li key={state}><span className="swatch" data-state={state}><Armchair size={14} aria-hidden="true" /></span>{copy[state]}</li>
        ))}
        <li><Accessibility size={15} aria-hidden="true" />{copy.companion}</li>
      </ul>
    </>
  )
}
