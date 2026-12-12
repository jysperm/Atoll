# The web interface is built first: the Go binary embeds web/dist, and the Go
# code does not compile without it.

.PHONY: build web test clean

build: web
	go build -o bin/atoll ./cmd/atoll

web:
	cd web && npm ci && npm run build

test: web
	go vet ./...
	go test ./...

clean:
	rm -rf bin web/dist
