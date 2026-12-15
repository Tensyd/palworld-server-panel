GO ?= go
CARGO ?= cargo
NATIVE = --manifest-path native/Cargo.toml --locked

.PHONY: build test check
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o bin/panel .
	$(CARGO) build $(NATIVE) --release
	install -m 755 native/target/release/panel-files bin/panel-files

test:
	$(CARGO) test $(NATIVE)
	$(CARGO) build $(NATIVE)
	PANEL_FILES_BIN="$(CURDIR)/native/target/debug/panel-files" $(GO) test -race ./...

check:
	test -z "$$(gofmt -l main.go main_test.go internal)"
	$(GO) vet ./...
	$(CARGO) fmt --manifest-path native/Cargo.toml --check
	$(CARGO) clippy $(NATIVE) --all-targets -- -D warnings
	bash -n install.sh
	bash -n docker/palworld-entrypoint.sh
