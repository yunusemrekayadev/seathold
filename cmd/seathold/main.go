package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/yunusemrekayadev/seathold/internal/booking"
	"github.com/yunusemrekayadev/seathold/internal/httpapi"
	"github.com/yunusemrekayadev/seathold/internal/live"
)

func environment(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func sweep(ctx context.Context, store booking.Store, publish func(string)) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check, cancel := context.WithTimeout(ctx, 3*time.Second)
			showings, err := store.Showings(check)
			if err != nil {
				slog.Warn("expiry scan could not read screenings", "error", err)
			}
			for _, showing := range showings {
				changed, err := store.Expire(check, showing.ID)
				if err != nil {
					slog.Warn("expiry scan could not release seats", "showing", showing.ID, "error", err)
				}
				if changed {
					publish(showing.ID)
				}
			}
			cancel()
		}
	}
}

func run(ctx context.Context) error {
	seconds, err := strconv.Atoi(environment("HOLD_SECONDS", "300"))
	if err != nil || seconds < 5 || seconds > 900 {
		return errors.New("HOLD_SECONDS must be between 5 and 900")
	}
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("invalid PostgreSQL configuration")
	}
	config.MaxConns = 12
	config.ConnConfig.RuntimeParams["statement_timeout"] = "4000"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()

	redisClient := redis.NewClient(&redis.Options{
		Addr:                  environment("REDIS_ADDR", "127.0.0.1:6379"),
		Password:              os.Getenv("REDIS_PASSWORD"),
		ContextTimeoutEnabled: true,
	})
	defer redisClient.Close()
	broker := live.NewBroker()
	store := booking.Store{DB: pool, TTL: time.Duration(seconds) * time.Second}
	publish := func(showID string) { live.Publish(redisClient, showID) }
	go broker.Listen(ctx, redisClient)
	go sweep(ctx, store, publish)

	api := httpapi.API{Store: store, Broker: broker, Publish: publish}
	server := &http.Server{
		Addr:              environment("LISTEN_ADDR", ":8080"),
		Handler:           api.Routes(http.FileServer(http.Dir(environment("STATIC_DIR", "/app/dist")))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       time.Minute,
		BaseContext:       func(_ net.Listener) context.Context { return ctx },
	}
	running := make(chan error, 1)
	go func() {
		slog.Info("SeatHold listening", "address", server.Addr)
		running <- server.ListenAndServe()
	}()
	select {
	case err = <-running:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("SeatHold stopped", "error", err)
		os.Exit(1)
	}
}
