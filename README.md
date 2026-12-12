# SeatHold

A bilingual reservation demo for an independent cinema. Pick seats, keep them on hold while checking out, and see changes from other browsers without reloading. Meridian Cinema, its screenings and the film are fictional. Checkout issues a demo booking reference and collects no payment or personal data.

![SeatHold booking screen with a selected pair of seats and the Tidal Hours film poster](docs/seathold-desktop.png)

## Features

- Choose one of two screenings, navigate the auditorium with arrow keys, and select up to six seats.
- Hold a group of seats for five minutes by default. Release the hold or complete simulated checkout. The same browser tab can recover a hold or receipt after reload.
- Follow live availability over Server-Sent Events. If a notification is missed, the browser also refreshes the board every ten seconds.
- Switch between English and Turkish, including prices in Turkish lira and screening times in Istanbul local time.

<details>
<summary>Turkish mobile view</summary>

<img src="docs/seathold-mobile-tr.png" alt="Turkish mobile seat map and active reservation timer" width="390" />

</details>

## Architecture

| Layer | Stack | Decision |
| --- | --- | --- |
| Interface | React, TypeScript, Vite | The booking hook owns the hold lifecycle. Typed components render the seat map, countdown, and receipt. |
| API | Go, standard HTTP library, pgx | Method-specific routing, bounded requests, and cancellable connection-pool queries keep the service small. |
| Inventory | PostgreSQL 18 | Row locking serializes mutations within one screening. SQL constraints keep reservations and seats tied to the proper screening. |
| Live updates | Redis 8, SSE | Redis Pub/Sub distributes committed availability changes across replicas. Browsers fetch a fresh PostgreSQL snapshot after each notification. |
| Delivery | Docker Compose, GitHub Actions | Compose provisions the demo and real test dependencies. CI verifies and packages the runtime for each branch. |

```mermaid
flowchart LR
    Browser[React cinema booking] -->|JSON API| API[Go HTTP service]
    API -->|Transactional inventory changes| PG[(PostgreSQL)]
    API -->|Invalidation after commit| R[(Redis Pub/Sub)]
    R --> Fanout[Go SSE fanout]
    Fanout -->|Inventory changed| Browser
    Sweep[Expiration worker] --> API
```

## Database

```mermaid
erDiagram
    SHOWING ||--o{ SHOWING_SEAT : contains
    SHOWING ||--o{ SEAT_HOLD : scopes
    SEAT_HOLD o|--o{ SHOWING_SEAT : claims
    SHOWING {
        text id PK
        timestamptz starts_at
        text auditorium
        bigint revision
    }
    SHOWING_SEAT {
        text showing_id PK,FK
        text id PK
        text row_label
        int number
        int price_minor
        bool accessible
        bool reserved
        bigint hold_id FK
    }
    SEAT_HOLD {
        bigint id PK
        text showing_id FK
        bytea token_hash UK
        text_array seat_ids
        int total_minor
        timestamptz expires_at
        text phase
        text reference UK
    }
```

The initialization service runs [the schema](db/schema.sql) and [demo seed](db/demo.sql) in one transaction. Mutations lock the screening row before checking prices, availability, or expiry. All requested seats are assigned together. PostgreSQL time determines expiry, and a new hold can claim an expired seat immediately. A background sweep clears expired claims and broadcasts changes. Checkout moves a hold to `confirmed` and saves one reference in the same transaction. A retry with the same capability returns that reference. Redis carries invalidation messages and the API keeps working if messages are missed. [PostgreSQL row locking](https://www.postgresql.org/docs/18/explicit-locking.html) · [Redis Pub/Sub delivery](https://redis.io/docs/latest/develop/pubsub/)

A browser-generated 256-bit capability identifies each hold and acts as its idempotency key. The browser keeps it in session storage and sends it in the Authorization header. PostgreSQL stores a SHA-256 hash. Seat prices are calculated server-side from integer minor units.

## Run locally

Docker with Compose is required. Use Node.js 24 or newer for browser testing and frontend development.

1. Copy [`.env.example`](.env.example) to `.env`.
2. Set a strong local `POSTGRES_PASSWORD`. Optionally set `SEATHOLD_PORT` or `HOLD_SECONDS`. Hold duration supports 5 to 900 seconds.
3. Run `docker compose up --build -d --wait`.
4. Open the [English demo](http://127.0.0.1:4215/) or the [Turkish demo](http://127.0.0.1:4215/?lang=tr).

Run `npm ci` and `npm run dev` with Compose on port 4215 for frontend hot reloading. Stop the stack with `docker compose down`.

| Method | Endpoint | Result |
| --- | --- | --- |
| GET | `/api/health` | Database readiness |
| GET | `/api/shows` | Screening schedule |
| GET | `/api/shows/{show}` | Current seat states and inventory revision |
| GET | `/api/shows/{show}/events` | SSE invalidations |
| POST | `/api/shows/{show}/hold` | Create or retry a hold with a JSON `seatIds` array |
| GET | `/api/shows/{show}/hold` | Read hold or receipt |
| DELETE | `/api/shows/{show}/hold` | Release an active hold |
| POST | `/api/shows/{show}/checkout` | Simulate checkout and return a receipt |

Hold and checkout endpoints require the same `Authorization: Bearer <64 hex characters>` capability. A different seat set with that capability returns a conflict.

## Tests and GitHub environments

```sh
docker compose --profile verify run --rm --build verify
npm ci
npm run typecheck
npx playwright install chromium
npm run test:e2e
```

Go verification runs vet, the race detector, and PostgreSQL/Redis integration tests. It checks competing seat holds, all-or-nothing selection, checkout replay, expiry recovery, and Redis delivery. Browser tests cover hold recovery, checkout retry, cross-session updates, Turkish keyboard navigation, and axe accessibility checks. Run the browser suite against a disposable database because it creates demo bookings. Set `SEATHOLD_BASE_URL` for a custom test port.

GitHub Actions runs on pushes to `main`, `dev`, and `test`, and on pull requests targeting these branches. After verification, the workflow attaches the image and test reports and records the revision in the corresponding GitHub Environment. A separate hosting target would be needed to publish the running demo.

## Future work

- Import real screening schedules and seat layouts per auditorium.
- Add signed staff workflows, per-client reservation quotas, and operational dashboards before opening inventory to the public.
- Integrate a payment sandbox with webhook reconciliation and cancellation rules.

## License and artwork

Application code is [MIT](LICENSE). Fonts are distributed under the SIL Open Font License. [DM Sans](public/media/DM-Sans-LICENSE.txt) · [Instrument Serif](public/media/Instrument-Serif-LICENSE.txt)

The [original Tidal Hours poster](public/media/tidal-hours.webp) was made with the built-in ImageGen tool.

> Use case: stylized-concept. Asset type: vertical film poster artwork for the original fictional independent film Tidal Hours, used on a cinema booking site. An empty coastal cliff and a small dark lighthouse toward the right, beyond calm ocean at blue hour under a huge pale amber moon halfway obscured by thin ocean haze. Moon reflection on water, distant silhouette of rocky shore, muted dark petrol-blue shadows with warm amber highlights, subtle 35 mm grain and cinematic realistic photography. Strong simple silhouette and editorial composition that reads at 112 by 150 pixels. Vertical 2:3 framing, full bleed. Artwork only. No lettering, no logos, no borders or watermarks.
