DATABASE_URL ?= postgres://postgres:signalmap@localhost:5433/signalmap?sslmode=disable
TEST_DATABASE_URL ?= postgres://postgres:signalmap@localhost:5433/signalmap_test?sslmode=disable
export GOTOOLCHAIN := local

.PHONY: db campus neon-campus campus-results server simulate check test-integration

# The init scripts run on a socket-only server first, so db waits for TCP.
db:
	docker build -t signalmap-db db
	docker start signalmap-db 2>/dev/null || docker run -d --name signalmap-db -p 5433:5432 \
		-e POSTGRES_PASSWORD=signalmap -e POSTGRES_DB=signalmap signalmap-db
	until docker exec signalmap-db pg_isready -q -h 127.0.0.1; do sleep 1; done

campus:
	cd server && SIGNALMAP_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/campus -fetch

# Loads the saved campus files into the Neon database in .env.local, over the direct (unpooled) connection.
neon-campus:
	set -a && . ./.env.local && cd server && SIGNALMAP_DATABASE_URL="$$DATABASE_URL_UNPOOLED" go run ./cmd/campus

# Summarizes the real readings in the Neon database into results/campus.json.
campus-results:
	set -a && . ./.env.local && psql "$$DATABASE_URL_UNPOOLED" -Atf results/campus.sql > results/campus.json

server:
	cd server && SIGNALMAP_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/server

# Needs a server started with SIGNALMAP_DOWNLOAD_BYTES=1000000 SIGNALMAP_UPLOAD_BYTES=500000 make server
# and an empty readings table. Writes results/filter.json and results/latency.json.
simulate:
	cd server && SIGNALMAP_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/simulate

check:
	cd server && test -z "$$(gofmt -l .)" && go vet ./... && golangci-lint run ./... && go test ./...
	cd mobile && npm run check

test-integration:
	cd server && SIGNALMAP_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -p 1 -tags integration ./...
