FROM golang:1.27.3-trixie AS builder

RUN apt-get update && \
    apt-get install -y sudo debootstrap schroot && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# COVER=true builds a coverage-instrumented binary (used by the e2e tests; data goes to $GOCOVERDIR).
ARG COVER=false
RUN if [ "$COVER" = "true" ]; then COVER_FLAGS="-cover -coverpkg=./..."; fi; \
    CGO_ENABLED=0 GOOS=linux go build $COVER_FLAGS -o /worker-service ./cmd

FROM debian:trixie-slim

# upgrade pulls security fixes the base image tag doesn't have yet
RUN apt-get update && apt-get upgrade -y && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=builder /worker-service /app/worker-service

ENV DOCKER_HOST=unix:///var/run/docker.sock

ENTRYPOINT [ "/app/worker-service" ]
