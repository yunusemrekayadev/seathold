package booking

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	DB  *pgxpool.Pool
	TTL time.Duration
}

func (store Store) Showings(ctx context.Context) ([]Showing, error) {
	rows, err := store.DB.Query(ctx, "SELECT id, starts_at, auditorium FROM showing ORDER BY starts_at, id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Showing])
}

func (store Store) Board(ctx context.Context, showID string) (Board, error) {
	var board Board
	rows, err := store.DB.Query(ctx, `
		SELECT sh.id, sh.starts_at, sh.auditorium, sh.revision,
		       s.id, s.row_label, s.number, s.price_minor, s.accessible,
		       CASE WHEN s.reserved OR h.phase = 'confirmed' THEN 'booked'
		            WHEN h.phase = 'held' AND h.expires_at > statement_timestamp() THEN 'held'
		            ELSE 'available' END
		FROM showing sh JOIN showing_seat s ON s.showing_id = sh.id
		LEFT JOIN seat_hold h ON h.showing_id = sh.id AND h.id = s.hold_id
		WHERE sh.id = $1 ORDER BY s.row_label, s.number`, showID)
	if err != nil {
		return board, err
	}
	defer rows.Close()
	for rows.Next() {
		var seat Seat
		err = rows.Scan(&board.Showing.ID, &board.Showing.StartsAt, &board.Showing.Auditorium,
			&board.Revision, &seat.ID, &seat.Row, &seat.Number, &seat.Price, &seat.Accessible, &seat.State)
		if err != nil {
			return board, err
		}
		board.Seats = append(board.Seats, seat)
	}
	if err = rows.Err(); err != nil {
		return board, err
	}
	if len(board.Seats) == 0 {
		return board, ErrNotFound
	}
	return board, nil
}

type queryRower interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func lookup(ctx context.Context, db queryRower, token [32]byte) (int64, Hold, error) {
	var id int64
	var hold Hold
	err := db.QueryRow(ctx, `
		SELECT id, showing_id, seat_ids, total_minor, expires_at, statement_timestamp(),
		       CASE WHEN phase = 'held' AND expires_at <= statement_timestamp() THEN 'expired' ELSE phase END,
		       COALESCE(reference, '')
		FROM seat_hold WHERE token_hash = $1`, token[:]).Scan(
		&id, &hold.ShowID, &hold.SeatIDs, &hold.Total, &hold.ExpiresAt, &hold.ServerNow, &hold.State, &hold.Reference)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return id, hold, err
}

func (store Store) Hold(ctx context.Context, showID string, token [32]byte) (Hold, error) {
	_, hold, err := lookup(ctx, store.DB, token)
	if err == nil && hold.ShowID != showID {
		err = ErrNotFound
	}
	return hold, err
}

// Inventory mutations for a screening share one row lock. Checkout, expiry
// and hold creation observe the database clock after taking that lock.
func (store Store) lockShowing(ctx context.Context, showID string) (pgx.Tx, time.Time, error) {
	tx, err := store.DB.Begin(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	var lockedID string
	err = tx.QueryRow(ctx, "SELECT id FROM showing WHERE id = $1 FOR UPDATE", showID).Scan(&lockedID)
	if err == nil {
		var now time.Time
		err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now)
		if err == nil {
			return tx, now, nil
		}
	}
	_ = tx.Rollback(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return nil, time.Time{}, err
}

func commitChange(ctx context.Context, tx pgx.Tx, showID string) error {
	if _, err := tx.Exec(ctx, "UPDATE showing SET revision = revision + 1 WHERE id = $1", showID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func replay(existing Hold, showID string, seatIDs []string) (Hold, bool, error) {
	if existing.ShowID != showID || !slices.Equal(existing.SeatIDs, seatIDs) {
		return Hold{}, false, ErrReplay
	}
	return existing, false, nil
}

func (store Store) Create(ctx context.Context, showID string, token [32]byte, requested []string) (Hold, bool, error) {
	seatIDs, err := CanonicalSeats(requested)
	if err != nil {
		return Hold{}, false, err
	}
	tx, now, err := store.lockShowing(ctx, showID)
	if err != nil {
		return Hold{}, false, err
	}
	defer tx.Rollback(ctx)
	_, existing, err := lookup(ctx, tx, token)
	if err == nil {
		return replay(existing, showID, seatIDs)
	}
	if !errors.Is(err, ErrNotFound) {
		return Hold{}, false, err
	}

	var count, available, total int
	err = tx.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE NOT s.reserved AND
		       (h.id IS NULL OR h.phase IN ('released', 'expired') OR (h.phase = 'held' AND h.expires_at <= $3))),
		       COALESCE(sum(s.price_minor), 0)
		FROM showing_seat s LEFT JOIN seat_hold h ON h.showing_id = s.showing_id AND h.id = s.hold_id
		WHERE s.showing_id = $1 AND s.id = ANY($2)`, showID, seatIDs, now).Scan(&count, &available, &total)
	if err != nil {
		return Hold{}, false, err
	}
	if count != len(seatIDs) {
		return Hold{}, false, ErrInvalid
	}
	if available != count {
		return Hold{}, false, ErrUnavailable
	}

	hold := Hold{ShowID: showID, SeatIDs: seatIDs, Total: total, State: "held", ServerNow: now, ExpiresAt: now.Add(store.TTL)}
	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO seat_hold (showing_id, token_hash, seat_ids, total_minor, expires_at)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (token_hash) DO NOTHING RETURNING id, expires_at`,
		showID, token[:], seatIDs, total, hold.ExpiresAt).Scan(&id, &hold.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_, existing, err = lookup(ctx, tx, token)
		if err == nil {
			return replay(existing, showID, seatIDs)
		}
	}
	if err != nil {
		return Hold{}, false, err
	}
	if _, err = tx.Exec(ctx, "UPDATE showing_seat SET hold_id = $3 WHERE showing_id = $1 AND id = ANY($2)",
		showID, seatIDs, id); err != nil {
		return Hold{}, false, err
	}
	err = commitChange(ctx, tx, showID)
	return hold, err == nil, err
}

func (store Store) Finish(ctx context.Context, showID string, token [32]byte, checkout bool) (Hold, bool, error) {
	tx, now, err := store.lockShowing(ctx, showID)
	if err != nil {
		return Hold{}, false, err
	}
	defer tx.Rollback(ctx)

	id, hold, err := lookup(ctx, tx, token)
	if err != nil {
		return Hold{}, false, err
	}
	if hold.ShowID != showID {
		return Hold{}, false, ErrNotFound
	}
	hold.ServerNow = now
	if checkout && hold.State == "confirmed" {
		return hold, false, nil
	}
	if !checkout && (hold.State == "released" || hold.State == "expired") {
		return hold, false, nil
	}
	if hold.State != "held" {
		return hold, false, ErrClosed
	}

	if checkout {
		hold.State = "confirmed"
		hold.Reference = strings.ToUpper(rand.Text())
		_, err = tx.Exec(ctx, "UPDATE seat_hold SET phase = 'confirmed', reference = $2 WHERE id = $1", id, hold.Reference)
	} else {
		hold.State = "released"
		_, err = tx.Exec(ctx, "UPDATE seat_hold SET phase = 'released' WHERE id = $1", id)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE showing_seat SET hold_id = NULL WHERE showing_id = $1 AND hold_id = $2", showID, id)
		}
	}
	if err == nil {
		err = commitChange(ctx, tx, showID)
	}
	return hold, err == nil, err
}

func (store Store) Expire(ctx context.Context, showID string) (bool, error) {
	tx, now, err := store.lockShowing(ctx, showID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	changed, err := tx.Exec(ctx, "UPDATE seat_hold SET phase = 'expired' WHERE showing_id = $1 AND phase = 'held' AND expires_at <= $2",
		showID, now)
	if err != nil || changed.RowsAffected() == 0 {
		return false, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE showing_seat s SET hold_id = NULL
		FROM seat_hold h WHERE s.showing_id = $1 AND s.hold_id = h.id AND h.phase = 'expired'`, showID)
	if err == nil {
		err = commitChange(ctx, tx, showID)
	}
	return err == nil, err
}
