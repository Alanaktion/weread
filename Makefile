.PHONY: build web server dev test check clean

build: web server

web:
	cd web && npm ci && npm run build

server:
	CGO_ENABLED=0 go build -trimpath -o weread ./cmd/weread

# Run the Go server and the Vite dev server (with /api proxied to Go).
dev:
	@echo "Run in two terminals:"
	@echo "  go run ./cmd/weread -library /path/to/books"
	@echo "  cd web && npm run dev"

test:
	go test ./...

check: test
	go vet ./...
	cd web && npm run check

clean:
	rm -rf weread web/.svelte-kit && find web/build -mindepth 1 ! -name .gitkeep -delete
