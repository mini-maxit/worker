#!/bin/bash
# Runs the worker's Docker-backed test suites.
#
#   tests/run.sh integration   component tests (-tags=integration) against a real RabbitMQ and Docker
#   tests/run.sh e2e           the worker container end to end (-tags=e2e), with coverage in coverage-e2e.txt
#
# Containers and volumes are removed when the script exits, however it exits.

set -euo pipefail

MODE="${1:-}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Run from the repo root: test packages and compose paths are relative to it.
cd "$ROOT_DIR"

case "$MODE" in
    integration)
        COMPOSE=(docker compose -f tests/integration/docker-compose.test.yml)
        ;;
    e2e)
        # The e2e override builds the worker with -cover and writes coverage data to ./coverage-e2e.
        COMPOSE=(docker compose -f docker-compose.yaml -f tests/e2e/docker-compose.e2e.yml)
        ;;
    *)
        echo "Usage: $0 integration|e2e" >&2
        exit 2
        ;;
esac

# Detect platform and configure DOCKER_HOST if needed
if [ -z "${DOCKER_HOST:-}" ]; then
    if [[ "$OSTYPE" == "darwin"* ]]; then
        export DOCKER_HOST="unix://$HOME/.docker/run/docker.sock"
        echo "[*] Detected macOS. Setting DOCKER_HOST=$DOCKER_HOST"
    elif [[ "$OSTYPE" == "linux-gnu"* ]]; then
        export DOCKER_HOST="unix:///var/run/docker.sock"
        echo "[*] Detected Linux. Setting DOCKER_HOST=$DOCKER_HOST"
    fi
fi

if ! docker ps &>/dev/null; then
    echo "[ERROR] Docker daemon is not accessible at ${DOCKER_HOST:-default}"
    exit 1
fi
echo "[OK] Docker daemon is accessible"

cleanup() {
    echo ""
    echo "[*] Stopping all containers..."
    "${COMPOSE[@]}" down -v
}
trap cleanup EXIT

# wait_for <name> <command...>: retries the command once a second, up to 30 times.
wait_for() {
    local name="$1" attempt=0
    shift
    echo "[*] Waiting for $name to be ready..."
    until "$@" &>/dev/null; do
        attempt=$((attempt + 1))
        if [ "$attempt" -ge 30 ]; then
            echo "[ERROR] $name failed to start after 30 attempts"
            exit 1
        fi
        sleep 1
    done
    echo "[OK] $name is ready"
}

EXIT_CODE=0

if [ "$MODE" = "integration" ]; then
    "${COMPOSE[@]}" up -d rabbitmq
    wait_for RabbitMQ docker exec rabbitmq rabbitmqctl status

    # The executor's integration tests need runtime images; CI runs them in sandbox-tests.yaml.
    for suite in ./internal/docker/... ./internal/rabbitmq/...; do
        echo ""
        echo "[*] go test -tags=integration $suite"
        go test -v -tags=integration -timeout 5m "$suite" || EXIT_CODE=1
    done
else
    COVER_DIR="$ROOT_DIR/coverage-e2e"
    rm -rf "$COVER_DIR" coverage-e2e.txt
    mkdir -p "$COVER_DIR"

    "${COMPOSE[@]}" up -d --build
    wait_for RabbitMQ docker exec rabbitmq rabbitmqctl status
    wait_for "file storage" curl -s http://localhost:8081/
    echo "[*] Giving the worker time to connect..."
    sleep 10

    echo ""
    echo "[*] go test -tags=e2e ./tests/e2e/..."
    go test -v -tags=e2e -timeout 10m ./tests/e2e/... || EXIT_CODE=1

    # Stop the worker with SIGTERM so it exits cleanly and writes its coverage data.
    echo ""
    echo "[*] Stopping worker and collecting coverage..."
    "${COMPOSE[@]}" stop go_app
    if [ -n "$(ls -A "$COVER_DIR" 2>/dev/null)" ]; then
        go tool covdata percent -i="$COVER_DIR"
        go tool covdata textfmt -i="$COVER_DIR" -o coverage-e2e.txt
        echo "[OK] Coverage profile written to coverage-e2e.txt"
    else
        echo "[WARN] No coverage data was written by the worker"
    fi
fi

echo ""
if [ "$EXIT_CODE" -eq 0 ]; then
    echo "[OK] All $MODE tests passed"
else
    echo "[ERROR] $MODE tests failed"
fi
exit "$EXIT_CODE"
