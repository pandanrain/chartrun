# Stage 1: Build minimal React 19 console
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/tsconfig.json web/vite.config.ts web/index.html ./
RUN npm install
COPY web/src ./src
RUN npm run build

# Stage 2: Build single Go binary (with embedded web/dist & DuckDB)
FROM golang:1.25-bookworm AS go-builder
ARG BUILD_TAGS=""
ARG LICENSE_PUBKEY=""
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd ./cmd
COPY ee ./ee
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=1 go build \
    -tags "${BUILD_TAGS}" \
    -ldflags "-s -w -X github.com/pandanrain/chartrun/internal/pro.BuiltinPublicKeyB64=${LICENSE_PUBKEY}" \
    -o /out/chartrun ./cmd/chartrun

# Stage 3: Minimal runtime with Python3 for script extractors
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    python3 \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=go-builder /out/chartrun /usr/local/bin/chartrun
COPY examples/workspace /app/workspace
COPY scripts/seed_demo.py /app/scripts/seed_demo.py
EXPOSE 8080
ENV CHARTRUN_MASTER_KEY="change-me-in-production"
ENTRYPOINT ["chartrun"]
CMD ["serve", "--addr", ":8080", "--db", "/data/chartrun.db", "--workspace", "/app/workspace", "--cache-dir", "/data/cache"]
