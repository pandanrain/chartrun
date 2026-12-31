# Stage 1: Build minimal React 19 console
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/tsconfig.json web/vite.config.ts web/index.html ./
RUN npm ci --no-audit --no-fund
COPY web/src ./src
COPY web/public ./public
RUN npm run build

# Stage 2: Build unified single Go binary (with embedded web/dist & DuckDB)
FROM golang:1.25-bookworm AS go-builder
ARG VERSION="v0.1.0"
ARG LICENSE_PUBKEY=""
ARG BUILD_DATE=""
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY ee ./ee
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
RUN MOD=$(go list -m) && CGO_ENABLED=1 go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION} -X ${MOD}/internal/pro.BuiltinPublicKeyB64=${LICENSE_PUBKEY} -X ${MOD}/internal/pro.BuildDate=${BUILD_DATE}" \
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
CMD ["start", "--addr", ":8080", "--db", "/data/chartrun.db", "--workspace", "/app/workspace", "--cache-dir", "/data/cache"]
