# syntax=docker/dockerfile:1

# Stage 1: Build Frontend SPA
FROM node:22-alpine AS web-builder
WORKDIR /app/web
RUN npm install -g pnpm@11
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/index.html web/tsconfig.json web/vite.config.ts web/postcss.config.js web/tailwind.config.js ./
COPY web/src ./src
RUN pnpm build && touch dist/.keep

# Stage 2: Build Go Single Binary (with embedded web/dist)
FROM golang:1.26-alpine AS go-builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY embed.go ./
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web-builder /app/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sealo ./cmd/sealo

# Stage 3: Minimal Runtime Image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget \
    && mkdir -p /app/data
WORKDIR /app
COPY --from=go-builder /out/sealo /app/sealo
RUN chmod +x /app/sealo

ENV TZ=UTC \
    SEALO_HTTP_ADDR=:8080 \
    SEALO_DATA_DIR=/app/data \
    SEALO_NO_BROWSER=1

EXPOSE 8080
VOLUME ["/app/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1 || exit 1

CMD ["/app/sealo"]
