package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/yunusemrekayadev/seathold/internal/booking"
	"github.com/yunusemrekayadev/seathold/internal/live"
)

type fixture struct {
	URL   string
	Show  string
	Store booking.Store
}

func setup(t *testing.T) fixture {
	t.Helper()
	if os.Getenv("SEATHOLD_INTEGRATION") == "" {
		t.Skip("run the Compose verification service to exercise PostgreSQL and Redis")
	}
	ctx, cancel := context.WithCancel(context.Background())
	db, err := pgxpool.New(ctx, "")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	t.Cleanup(func() { _ = client.Close() })
	broker := live.NewBroker()
	go broker.Listen(ctx, client)
	t.Cleanup(cancel)
	store := booking.Store{DB: db, TTL: 60 * time.Second}
	server := httptest.NewServer((API{
		Store: store, Broker: broker, Publish: func(show string) { live.Publish(client, show) },
	}).Routes(http.NotFoundHandler()))
	t.Cleanup(server.Close)

	show := "test-" + strings.ToLower(rand.Text())
	if _, err = db.Exec(ctx, "INSERT INTO showing (id, starts_at, auditorium) VALUES ($1, '2099-01-01T18:00:00Z', 'T')", show); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, table := range []string{"showing_seat", "seat_hold", "showing"} {
			column := "showing_id"
			if table == "showing" {
				column = "id"
			}
			if _, err := db.Exec(clean, "DELETE FROM "+table+" WHERE "+column+" = $1", show); err != nil {
				t.Error(err)
			}
		}
	})
	_, err = db.Exec(ctx, `
		INSERT INTO showing_seat (showing_id, id, row_label, number, price_minor, reserved)
		VALUES ($1, 'A1', 'A', 1, 27000, false), ($1, 'A2', 'A', 2, 34000, false),
		       ($1, 'A3', 'A', 3, 34000, true)`, show)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{URL: server.URL, Show: show, Store: store}
}

func newToken() string {
	var value [32]byte
	_, _ = rand.Read(value[:])
	return hex.EncodeToString(value[:])
}

type reply struct {
	code int
	body []byte
	err  error
}

func (f fixture) call(method, resource, token, body string) reply {
	path := f.URL + "/api/shows/" + f.Show + resource
	if strings.HasPrefix(resource, "/api/") {
		path = f.URL + resource
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewBufferString(body))
	if err != nil {
		return reply{err: err}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return reply{err: err}
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return reply{code: res.StatusCode, body: data, err: err}
}

func (r reply) require(t *testing.T, status int, into any) {
	t.Helper()
	if r.err != nil || r.code != status {
		t.Fatalf("expected status %d, got %d (%s): %v", status, r.code, r.body, r.err)
	}
	if into != nil {
		if err := json.Unmarshal(r.body, into); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAtomicReservationAndReplay(t *testing.T) {
	f := setup(t)
	token := newToken()
	f.call(http.MethodPost, "/hold", token, `{"seatIds":["A1","A3"]}`).require(t, 409, nil)
	var initial booking.Board
	f.call(http.MethodGet, "", "", "").require(t, 200, &initial)
	if initial.Seats[0].State != "available" || initial.Revision != 0 {
		t.Fatalf("failed all-or-nothing reservation mutated the board: %+v", initial)
	}

	type attempt struct {
		token string
		reply reply
	}
	start := make(chan struct{})
	results := make(chan attempt, 12)
	for range 12 {
		go func() {
			token := newToken()
			<-start
			results <- attempt{token, f.call(http.MethodPost, "/hold", token, `{"seatIds":["A1","A2"]}`)}
		}()
	}
	close(start)
	var winners []attempt
	for range 12 {
		result := <-results
		if result.reply.code == 201 {
			winners = append(winners, result)
		} else {
			result.reply.require(t, 409, nil)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("expected one successful competing hold, got %d", len(winners))
	}

	token = winners[0].token
	var original, replay booking.Hold
	winners[0].reply.require(t, 201, &original)
	f.call(http.MethodPost, "/hold", token, `{"seatIds":["A2","A1"]}`).require(t, 200, &replay)
	if original.Total != 61000 || !original.ExpiresAt.Equal(replay.ExpiresAt) || replay.State != "held" {
		t.Fatalf("hold retry changed the result: %+v vs %+v", original, replay)
	}
	f.call(http.MethodPost, "/hold", token, `{"seatIds":["A2"]}`).require(t, 409, nil)

	checkouts := make(chan reply, 8)
	for range 8 {
		go func() { checkouts <- f.call(http.MethodPost, "/checkout", token, "") }()
	}
	var reference string
	for range 8 {
		var receipt booking.Hold
		(<-checkouts).require(t, 200, &receipt)
		if reference == "" {
			reference = receipt.Reference
		}
		if receipt.State != "confirmed" || reference == "" || reference != receipt.Reference {
			t.Fatalf("checkout failed to return a single stable receipt: %+v", receipt)
		}
	}
	f.call(http.MethodDelete, "/hold", token, "").require(t, 409, nil)
	var final booking.Board
	f.call(http.MethodGet, "", "", "").require(t, 200, &final)
	if final.Revision != 2 || final.Seats[0].State != "booked" || final.Seats[1].State != "booked" {
		t.Fatalf("unexpected confirmed inventory: %+v", final)
	}
}

func TestExpirationReleaseAndRecovery(t *testing.T) {
	f := setup(t)
	token := newToken()
	f.call(http.MethodPost, "/hold", token, `{"seatIds":["A1","A2"]}`).require(t, 201, nil)
	_, err := f.Store.DB.Exec(t.Context(), "UPDATE seat_hold SET expires_at = clock_timestamp() WHERE showing_id = $1", f.Show)
	if err != nil {
		t.Fatal(err)
	}
	var expired booking.Hold
	f.call(http.MethodGet, "/hold", token, "").require(t, 200, &expired)
	if expired.State != "expired" {
		t.Fatal(expired.State)
	}
	f.call(http.MethodPost, "/checkout", token, "").require(t, 409, nil)

	next := newToken()
	f.call(http.MethodPost, "/hold", next, `{"seatIds":["A1"]}`).require(t, 201, nil)
	changed, err := f.Store.Expire(t.Context(), f.Show)
	if err != nil || !changed {
		t.Fatalf("expiry sweep = %v, %v", changed, err)
	}

	var board booking.Board
	f.call(http.MethodGet, "", "", "").require(t, 200, &board)
	if board.Seats[0].State != "held" || board.Seats[1].State != "available" || board.Revision != 3 {
		t.Fatalf("sweeper released a newer hold or missed expired seats: %+v", board)
	}
	f.call(http.MethodDelete, "/hold", next, "").require(t, 200, nil)
	f.call(http.MethodDelete, "/hold", next, "").require(t, 200, nil)
	f.call(http.MethodGet, "", "", "").require(t, 200, &board)
	if board.Seats[0].State != "available" || board.Revision != 4 {
		t.Fatalf("release or repeated release mutated unexpected seats: %+v", board)
	}
}

func TestRedisInvalidationAndValidation(t *testing.T) {
	f := setup(t)
	f.call(http.MethodGet, "/api/health", "", "").require(t, 200, nil)
	var shows []booking.Showing
	f.call(http.MethodGet, "/api/shows", "", "").require(t, 200, &shows)
	if len(shows) < 3 {
		t.Fatalf("expected demo screens and fixture: %v", shows)
	}
	token := newToken()
	f.call(http.MethodPost, "/hold", "", `{"seatIds":["A1"]}`).require(t, 401, nil)
	for _, invalid := range []string{`{"seatIds":["A1","A1"]}`, `{"seatIds":["Z9"]}`, `{"seatIds":["A1"],"price":1}`, `{"seatIds":["A1"]} true`} {
		f.call(http.MethodPost, "/hold", token, invalid).require(t, 400, nil)
	}
	f.call(http.MethodGet, "/hold", token, "").require(t, 404, nil)
	f.call(http.MethodGet, "/api/shows/missing/events", "", "").require(t, 404, nil)

	client := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_ADDR")})
	defer client.Close()
	until := time.Now().Add(3 * time.Second)
	for {
		count, err := client.PubSubNumSub(t.Context(), live.Channel).Result()
		if err != nil {
			t.Fatal(err)
		}
		if count[live.Channel] > 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("Redis subscriber did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	url := fmt.Sprintf("%s/api/shows/%s/events", f.URL, f.Show)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	readEvent := func() {
		t.Helper()
		var message string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				break
			}
			message += line
		}
		if message != "event: inventory\ndata: refresh\n" {
			t.Fatalf("unexpected SSE message %q", message)
		}
	}
	readEvent()
	f.call(http.MethodPost, "/hold", token, `{"seatIds":["A1"]}`).require(t, 201, nil)
	readEvent()
}
