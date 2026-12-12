FROM node:24-alpine AS web
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY index.html vite.config.ts tsconfig.json ./
COPY public ./public
COPY src ./src
RUN npm run build

FROM golang:1.26.4-alpine AS go-base
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

FROM go-base AS verify
RUN apk add --no-cache gcc musl-dev
CMD ["sh", "-ec", "go vet ./... && go test -race -coverpkg=./... -coverprofile=/tmp/coverage.out ./... && go tool cover -func=/tmp/coverage.out"]

FROM go-base AS server
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/seathold ./cmd/seathold

FROM alpine:3.24 AS runtime
WORKDIR /app
RUN addgroup -S cinema && adduser -S -G cinema cinema
COPY --from=server /out/seathold /usr/local/bin/seathold
COPY --from=web /app/dist /app/dist
USER cinema
EXPOSE 8080
ENTRYPOINT ["seathold"]
