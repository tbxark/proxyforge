# proxygen: a Go program (backend, CLI) with a Vite + React UI that is embedded into the binary.

API_ADDR ?= 127.0.0.1:8787

.PHONY: prepare dev install

# Install the frontend dependencies.
prepare:
	cd web && pnpm install

# Go backend and Vite dev server side by side; open the Vite address (it forwards /api to the backend).
dev:
	@trap 'kill 0' INT TERM EXIT; \
	go run ./cmd/proxygen serve --addr $(API_ADDR) & \
	cd web && PROXYGEN_API=http://$(API_ADDR) pnpm dev --host 127.0.0.1 & \
	wait

# Build the UI, then embed it in the proxygen binary and install it.
install:
	cd web && pnpm build
	@touch internal/webui/dist/.gitkeep
	go install ./cmd/proxygen
