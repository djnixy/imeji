# ---- Build stage ----
FROM golang:1.23-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    gcc \
    libc6-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src

COPY go.mod ./
COPY . .

# Generate go.sum and download dependencies
RUN go mod tidy && go mod download

# Build single unified binary with SQLite FTS5 enabled
RUN CGO_ENABLED=1 go build -tags "fts5" -ldflags="-s -w" -o /out/imeji ./cmd/imeji

# ---- Runtime stage ----
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    ffmpeg \
    libvips-tools \
    sqlite3 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=builder /out/imeji /usr/local/bin/imeji

RUN mkdir -p /app/data/logs /app/data/thumbs

EXPOSE 5000

CMD ["imeji"]
