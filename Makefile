# The one version of the program, the app and the API's spec: that of the release
# tag, without its v, and what came after it. Without a tag it is 0.0.0 and the
# commit. The app needs a semantic version. A release sets it: its tag comes last.
VERSION:=$(shell git describe --tags --match 'v[0-9]*' --always --dirty | sed -E '/^v/!s/^/0.0.0-g/; s/^v//')

.DEFAULT_GOAL:=build

.PHONY: run fmt vet web build build-go install app check-app generate lint-spec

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

# The same, installed in ~/.ticketer/bin as the released one would be.
install: build
	./install.sh --binary ./ticketer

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
	$(TAURI_BUILD)

TAURI_BUILD=cd src-tauri && CI=true pnpm dlx @tauri-apps/cli@2.12.3 build --config '{"version":"$(VERSION)"}' $(TAURI_FLAGS)

# The name Tauri looks for.
SIDECAR=src-tauri/binaries/ticketer-$(shell rustc --print host-tuple)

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

### RELEASES

# .github/workflows/release.yaml runs these for each release, with the VERSION
# that release-plan gives. Here they do the same and publish nothing. The files
# go to ./dist.

.PHONY: version release-plan release-dry-run release-binaries release-app release-checksums release-check

# All of it, on a Mac. Needs Go, Node, pnpm and Rust with both of its targets:
#   rustup target add aarch64-apple-darwin x86_64-apple-darwin
# To keep the DMG's app apart from an installed one, build it as "Ticketer Test":
#   make release-dry-run TAURI_FLAGS="--config tauri.test.conf.json"
release-dry-run:
	$(MAKE) release-binaries
	$(MAKE) release-app
	$(MAKE) release-checksums
	$(MAKE) release-check

version:
	@echo $(VERSION)

# The version that this commit gets if it is released, and the notes in
# dist/notes.md. Prints nothing if it has no change worth a release.
release-plan:
	@cd release && pnpm install --frozen-lockfile --ignore-scripts >&2
	@mkdir -p dist
	@node release/plan.mjs dist/notes.md

release-binaries: web
	release/binaries.sh $(VERSION)

# One DMG for Apple silicon and Intel, with the programs of release-binaries, and
# the licences in the app's Contents/Resources.
release-app:
	release/sidecars.sh
	$(TAURI_BUILD) --target universal-apple-darwin --config '{"bundle":{"resources":{"binaries/LICENSE":"LICENSE","binaries/THIRD_PARTY_LICENSES.txt":"THIRD_PARTY_LICENSES.txt"}}}'
	cp src-tauri/target/universal-apple-darwin/release/bundle/dmg/*.dmg dist/Ticketer.dmg

release-checksums:
	cd dist && shasum -a 256 *.tar.gz Ticketer.dmg spec.yaml > checksums.txt

# Tries what this computer can run, without Go and Node on the PATH.
release-check:
	release/check.sh $(VERSION)

### TESTING

.PHONY: test test-integration test-install

test:
	go run gotest.tools/gotestsum@v1.13.0 --format testdox -- -race -cover -tags=unit ./...

test-integration:
	go run gotest.tools/gotestsum@v1.13.0 --format testdox -- -race -cover -tags=integration ./...

# install.sh, without downloading anything.
test-install:
	release/install_test.sh

### SWAGGER

.PHONY: swagger-ui

swagger-ui:
	docker run -d -p 8080:8080 \
	--name ticketer-swagger-ui \
	--rm \
	-e SWAGGER_JSON=/app/openapi.yaml \
	-v $(CURDIR)/api/spec.yaml:/app/openapi.yaml \
	swaggerapi/swagger-ui
