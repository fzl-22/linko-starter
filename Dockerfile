# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM golang:1.27-alpine AS builder

ARG GIT_SHA=unknown
ARG BUILD_TIME=

WORKDIR /src

# Cache module downloads across builds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN BUILD_TIME_VAL="${BUILD_TIME:-$(date -u '+%Y-%m-%dT%H:%M:%SZ')}" && \
    CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags "-X boot.dev/linko/internal/build.GitSHA=${GIT_SHA} -X boot.dev/linko/internal/build.BuildTime=${BUILD_TIME_VAL}" \
    -o /out/linko ./cmd/linko

# ---- Runtime stage ----
FROM alpine:3.24

# ca-certificates: Linko calls out over HTTPS (New Relic ingest, external
# segment checks). tzdata keeps timestamps in the container's local time.
RUN apk add --no-cache ca-certificates tzdata

# Run as a non-root user.
RUN addgroup -S linko && adduser -S -G linko linko

COPY --from=builder /out/linko /usr/local/bin/linko

USER linko

EXPOSE 8899

ENTRYPOINT ["/usr/local/bin/linko"]
