package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yunusemrekayadev/seathold/internal/booking"
	"github.com/yunusemrekayadev/seathold/internal/live"
)

type API struct {
	Store   booking.Store
	Broker  *live.Broker
	Publish func(string)
}

func (api API) Routes(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", api.health)
	mux.HandleFunc("GET /api/shows", api.showings)
	mux.HandleFunc("GET /api/shows/{show}", api.board)
	mux.HandleFunc("GET /api/shows/{show}/events", api.events)
	mux.HandleFunc("GET /api/shows/{show}/hold", api.readHold)
	mux.HandleFunc("POST /api/shows/{show}/hold", api.createHold)
	mux.HandleFunc("DELETE /api/shows/{show}/hold", api.finish(false))
	mux.HandleFunc("POST /api/shows/{show}/checkout", api.finish(true))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	})
	mux.Handle("/", static)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if !strings.HasSuffix(r.URL.Path, "/events") {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			r = r.WithContext(ctx)
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	code := "service_unavailable"
	switch {
	case errors.Is(err, booking.ErrUnauthorized):
		status, code = http.StatusUnauthorized, booking.ErrUnauthorized.Error()
	case errors.Is(err, booking.ErrInvalid):
		status, code = http.StatusBadRequest, booking.ErrInvalid.Error()
	case errors.Is(err, booking.ErrNotFound):
		status, code = http.StatusNotFound, booking.ErrNotFound.Error()
	case errors.Is(err, booking.ErrUnavailable), errors.Is(err, booking.ErrReplay), errors.Is(err, booking.ErrClosed):
		status, code = http.StatusConflict, err.Error()
	default:
		slog.Warn("request failed", "error", err)
	}
	writeJSON(w, status, map[string]string{"error": code})
}

func respond(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (api API) health(w http.ResponseWriter, r *http.Request) {
	var ready int
	err := api.Store.DB.QueryRow(r.Context(), "SELECT 1 FROM showing LIMIT 1").Scan(&ready)
	respond(w, map[string]string{"status": "ok"}, err)
}

func (api API) showings(w http.ResponseWriter, r *http.Request) {
	items, err := api.Store.Showings(r.Context())
	respond(w, items, err)
}

func (api API) board(w http.ResponseWriter, r *http.Request) {
	board, err := api.Store.Board(r.Context(), r.PathValue("show"))
	respond(w, board, err)
}

func requestToken(r *http.Request) ([32]byte, error) {
	value, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return booking.TokenHash(value)
}

func (api API) readHold(w http.ResponseWriter, r *http.Request) {
	token, err := requestToken(r)
	if err != nil {
		writeError(w, err)
		return
	}
	hold, err := api.Store.Hold(r.Context(), r.PathValue("show"), token)
	respond(w, hold, err)
}

func (api API) createHold(w http.ResponseWriter, r *http.Request) {
	token, err := requestToken(r)
	if err != nil {
		writeError(w, err)
		return
	}
	body := struct {
		SeatIDs []string `json:"seatIds"`
	}{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&body); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(w, booking.ErrInvalid)
		return
	}

	showID := r.PathValue("show")
	hold, changed, err := api.Store.Create(r.Context(), showID, token, body.SeatIDs)
	if changed {
		api.Publish(showID)
		writeJSON(w, http.StatusCreated, hold)
		return
	}
	respond(w, hold, err)
}

func (api API) finish(checkout bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := requestToken(r)
		if err != nil {
			writeError(w, err)
			return
		}
		showID := r.PathValue("show")
		hold, changed, err := api.Store.Finish(r.Context(), showID, token, checkout)
		if changed {
			api.Publish(showID)
		}
		respond(w, hold, err)
	}
}

func (api API) events(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	var id string
	err := api.Store.DB.QueryRow(ctx, "SELECT id FROM showing WHERE id = $1", r.PathValue("show")).Scan(&id)
	cancel()
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = booking.ErrNotFound
		}
		writeError(w, err)
		return
	}

	updates, unsubscribe := api.Broker.Subscribe()
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	send := func(message string) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(4 * time.Second))
		_, err := fmt.Fprint(w, message)
		return err == nil && controller.Flush() == nil
	}
	const refresh = "event: inventory\ndata: refresh\n\n"
	if !send(refresh) {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case show := <-updates:
			if show == id && !send(refresh) {
				return
			}
		case <-ticker.C:
			if !send(": heartbeat\n\n") {
				return
			}
		}
	}
}
