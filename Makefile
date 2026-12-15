# The web interface is built first: the Go binary embeds web/dist, and the Go
# code does not compile without it.

.PHONY: build release web test clean

build: web
	go build -o bin/atoll ./cmd/atoll

# Go takes the version from the git tag, so run this in a clean clone of it.
release: web
	for target in linux-amd64 linux-arm64 darwin-arm64; do \
		CGO_ENABLED=0 GOOS=$${target%-*} GOARCH=$${target#*-} \
			sh scripts/go-licenses.sh > web/dist/go-licenses.txt || exit 1; \
		CGO_ENABLED=0 GOOS=$${target%-*} GOARCH=$${target#*-} \
			go build -trimpath -ldflags='-s -w' -o bin/release/atoll-$$target ./cmd/atoll || exit 1; \
	done

web:
	cd web && npm ci && npm run build
	sh scripts/go-licenses.sh > web/dist/go-licenses.txt

test: web
	go vet ./...
	go test ./...

clean:
	rm -rf bin web/dist
