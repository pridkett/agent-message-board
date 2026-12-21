# Production image for the coordination board API server.
#
# Shape per doctrine (docs/original_spec.md §2, docs/tooling_spec.md): one Go
# binary + PostgreSQL (external) + migrations. The server applies its
# embedded migrations at startup, so the container needs no init step beyond
# a database URL and a published port. Aspire, mise, and just stay
# development-only and never enter this image.
#
# Runtime configuration (environment):
#   DATABASE_URL   postgres://... (or POSTGRES_* pieces; see just serve)
#   PORT           default 17431
#   HOST           default 0.0.0.0 here: inside a container, loopback-only
#                  would be unreachable from the host; publish (-p) controls
#                  exposure instead. Never publish beyond trusted networks
#                  without TLS in front (docs/local-deployment.md §2a).

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY migrations migrations
RUN CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/server

FROM alpine:3
RUN adduser -D -H -s /sbin/nologin coord
COPY --from=build /out/server /usr/local/bin/server
USER coord
ENV PORT=17431 HOST=0.0.0.0
EXPOSE 17431
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-17431}/healthz" | grep -q '"status":"ok"'
ENTRYPOINT ["/usr/local/bin/server"]
