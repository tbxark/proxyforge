# proxygen: a Go program (backend, CLI) with a Vite + React UI that is embedded into the binary.
# Everything it saves lives in ~/.config/proxygen/ (set PROXYGEN_HOME to use another directory).
# Pass SERVER=us,sg to limit to some servers; extra flags go in ARGS (e.g. make deploy ARGS=--dry-run).

BIN      ?= bin/proxygen
API_ADDR ?= 127.0.0.1:8787
SEL = $(if $(SERVER),--server $(SERVER),)

# Bundle server: runs on BUNDLE_HOST as a systemd service behind Caddy (deploy/bundle).
BUNDLE_HOST ?= tecent
BUNDLE_ARCH ?= amd64
BUNDLE_TXT  ?= $(HOME)/.config/proxygen/bundle.txt
BUNDLE_BIN  := bin/proxygen-bundle

.PHONY: install dev build test generate configs deploy status bundle-encrypt bundle-deploy bundle-push

install:
	cd web && pnpm install

# Go backend and Vite dev server side by side; open the Vite address (it forwards /api to the backend).
dev:
	@trap 'kill 0' INT TERM EXIT; \
	go run ./cmd/proxygen serve --addr $(API_ADDR) & \
	cd web && PROXYGEN_API=http://$(API_ADDR) pnpm dev --host 127.0.0.1 & \
	wait

# Production: build the UI, then embed it in one self-contained binary.
build:
	cd web && pnpm build
	@touch internal/webui/dist/.gitkeep
	go build -o $(BIN) ./cmd/proxygen

test:
	go vet ./...
	go test ./...
	cd web && pnpm typecheck && pnpm test

# Server configs and client subscriptions of the graph in ~/.config/proxygen/graph.json, written to ~/.config/proxygen/out/.
generate: build
	$(BIN) generate $(ARGS)

# Client configs from the templates and canvas in ~/.config/proxygen/configs.json.
configs: build
	$(BIN) configs $(ARGS)

# Open ports -> upload -> sing-box check -> swap -> restart -> health check (auto rollback) -> prune ports -> probe nodes.
deploy: build
	$(BIN) deploy $(SEL) $(ARGS)

status: build
	$(BIN) status $(SEL)

# Encrypt ~/.config/proxygen/out into BUNDLE_TXT and print the links. Then run bundle-push.
bundle-encrypt:
	go run ./cmd/bundle-encrypt $(ARGS)

# Build the Linux binary, then install it with the systemd unit and restart. Does not touch the bundle text.
bundle-deploy:
	GOOS=linux GOARCH=$(BUNDLE_ARCH) CGO_ENABLED=0 go build -trimpath -o $(BUNDLE_BIN) ./cmd/bundle-server
	scp $(BUNDLE_BIN) $(BUNDLE_HOST):/usr/local/bin/proxygen-bundle.new
	scp deploy/bundle/proxygen-bundle.service $(BUNDLE_HOST):/etc/systemd/system/proxygen-bundle.service
	ssh $(BUNDLE_HOST) 'install -d -m 0755 /etc/proxygen && install -m 0755 /usr/local/bin/proxygen-bundle.new /usr/local/bin/proxygen-bundle && rm -f /usr/local/bin/proxygen-bundle.new && systemctl daemon-reload && systemctl enable proxygen-bundle && systemctl restart proxygen-bundle'

# Replace the encrypted text on the server. The rename is atomic; the server reloads it within a few seconds.
bundle-push:
	scp $(BUNDLE_TXT) $(BUNDLE_HOST):/etc/proxygen/bundle.txt.tmp
	ssh $(BUNDLE_HOST) 'chmod 0644 /etc/proxygen/bundle.txt.tmp && mv /etc/proxygen/bundle.txt.tmp /etc/proxygen/bundle.txt'
