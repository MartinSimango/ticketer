VERSION=$(shell git describe --tags --always --dirty)

.DEFAULT_GOAL:=build

.PHONY: run fmt vet web build build-go app check-app generate lint-spec

# Development data stays in ./.data, away from the installed app's, and so do
# Lua plugins.
run:
	TICKETER_DATA_DIR=$(CURDIR)/.data TICKETER_CONFIG_DIR=$(CURDIR)/.data/lua go run ./cmd/ticketer serve

fmt:
	go fmt ./...

vet: fmt
	go vet ./...

# Needs Node and pnpm. The output, apps/web/dist, is the same for every platform.
web:
	cd apps/web && pnpm install --frozen-lockfile && pnpm build

# The whole program. The webui tag embeds apps/web/dist.
build: web vet
	go build -tags webui -ldflags "-X 'main.Version=$(VERSION)'" -o ticketer ./cmd/ticketer

# Quicker, and without Node: the program without its web UI.
build-go: vet
	go build -ldflags "-X 'main.Version=$(VERSION)'" -o ticketer ./cmd/ticketer

# The desktop app and its DMG, in src-tauri/target/release/bundle, with
# ./ticketer inside. Also needs Rust. CI=true keeps Tauri from arranging the
# DMG's window with AppleScript, which opens Finder and needs a permission.
# To try the app next to an installed one, build it under another name:
#   make app TAURI_FLAGS="--config tauri.test.conf.json"
app: build
	mkdir -p src-tauri/binaries
	install -m 755 ticketer $(SIDECAR)
	cd src-tauri && CI=true pnpm dlx @tauri-apps/cli@2.12.3 build --config '{"version":"$(APP_VERSION)"}' $(TAURI_FLAGS)

# The name Tauri looks for.
SIDECAR=src-tauri/binaries/ticketer-$(shell rustc --print host-tuple)

# Tauri wants a semantic version. Without a release tag, git gives a commit.
APP_VERSION=$(shell echo '$(VERSION)' | sed -E '/^v?[0-9]+\.[0-9]+\.[0-9]+/!s/^/0.0.0-g/; s/^v//')

# Checks the app's Rust code. An empty file will do for the program inside.
check-app:
	mkdir -p src-tauri/binaries
	test -e $(SIDECAR) || touch $(SIDECAR)
	cd src-tauri && cargo fmt --check
	cd src-tauri && cargo clippy --locked --all-targets -- -D warnings
	cd src-tauri && cargo test --locked

generate:
	go generate ./...

lint-spec:
	spectral lint --fail-severity=warn api/spec.yaml

### TESTING

.PHONY: test test-integration record-mcp-contract

test:
	go run gotest.tools/gotestsum@v1.13.0 --format testdox -- -race -cover -tags=unit ./...

test-integration:
	go run gotest.tools/gotestsum@v1.13.0 --format testdox -- -race -cover -tags=integration ./...

# Asks the TypeScript MCP server for the answers that the contract test
# expects. Needs Node and pnpm install.
record-mcp-contract:
	go test -tags=integration ./internal/mcp -run TestContract -count=1 -record

### SWAGGER

.PHONY: swagger-ui

swagger-ui:
	docker run -d -p 8080:8080 \
	--name ticketer-swagger-ui \
	--rm \
	-e SWAGGER_JSON=/app/openapi.yaml \
	-v $(CURDIR)/api/spec.yaml:/app/openapi.yaml \
	swaggerapi/swagger-ui
