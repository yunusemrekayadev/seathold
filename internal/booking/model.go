package booking

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"time"
)

const MaximumSeats = 6

var (
	ErrInvalid      = errors.New("invalid_request")
	ErrUnauthorized = errors.New("invalid_token")
	ErrNotFound     = errors.New("not_found")
	ErrUnavailable  = errors.New("seats_unavailable")
	ErrReplay       = errors.New("request_mismatch")
	ErrClosed       = errors.New("hold_closed")
	seatCode        = regexp.MustCompile(`^[A-Z][1-9][0-9]?$`)
)

type Showing struct {
	ID         string    `json:"id"`
	StartsAt   time.Time `json:"startsAt"`
	Auditorium string    `json:"auditorium"`
}

type Seat struct {
	ID         string `json:"id"`
	Row        string `json:"row"`
	Number     int    `json:"number"`
	Price      int    `json:"price"`
	State      string `json:"state"`
	Accessible bool   `json:"accessible"`
}

type Board struct {
	Showing  Showing `json:"showing"`
	Seats    []Seat  `json:"seats"`
	Revision int64   `json:"revision"`
}

type Hold struct {
	ShowID    string    `json:"showId"`
	SeatIDs   []string  `json:"seatIds"`
	Total     int       `json:"total"`
	ExpiresAt time.Time `json:"expiresAt"`
	ServerNow time.Time `json:"serverNow"`
	State     string    `json:"state"`
	Reference string    `json:"reference,omitempty"`
}

func TokenHash(token string) ([32]byte, error) {
	var hash [32]byte
	if len(token) != 64 {
		return hash, ErrUnauthorized
	}
	decoded, err := hex.DecodeString(token)
	if err != nil {
		return hash, ErrUnauthorized
	}
	return sha256.Sum256(decoded), nil
}

func CanonicalSeats(ids []string) ([]string, error) {
	if len(ids) == 0 || len(ids) > MaximumSeats {
		return nil, ErrInvalid
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	for index, id := range ids {
		if !seatCode.MatchString(id) || (index > 0 && ids[index-1] == id) {
			return nil, ErrInvalid
		}
	}
	return ids, nil
}
