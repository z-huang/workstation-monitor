BINARY   := workstation-monitor
IMAGE    := workstation-monitor:latest
PREFIX   ?= /usr/local
BINDIR   := $(PREFIX)/bin
UNITDIR  := /etc/systemd/system
SERVICE  := workstation-monitor.service
TUI      := wsmon

.PHONY: bpf build run tui run-tui test vet fmt docker-build clean install uninstall install-service uninstall-service

build:
	go build -o bin/$(BINARY) ./cmd/workstation-monitor

run: build
	./bin/$(BINARY)

# FLEET_* env vars set at build time are baked into the binary (see README).
tui:
	cargo build --release --manifest-path tui/Cargo.toml
	install -Dm755 tui/target/release/$(TUI) bin/$(TUI)

run-tui: tui
	./bin/$(TUI)

# Regenerate the committed eBPF object (internal/collector/nfsproc_bpfel.*) after
# editing internal/collector/bpf/*.c. Runs clang in the CI build image, so the host
# needs only docker.
bpf:
	docker run --rm -v $(CURDIR):/src -w /src -e HOST_UID=$$(id -u) -e HOST_GID=$$(id -g) golang:1.27-bookworm sh -ec '\
		apt-get update -qq && apt-get install -y -qq clang llvm libbpf-dev >/dev/null; \
		git config --global --add safe.directory /src; \
		BPF2GO_CFLAGS="-O2 -g -Wall -Werror -I/usr/include/$$(uname -m)-linux-gnu" go generate ./internal/collector/; \
		chown $$HOST_UID:$$HOST_GID internal/collector/nfsproc_bpfel.*'

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

docker-build:
	docker build -t $(IMAGE) .

clean:
	rm -rf bin

install: build
	install -Dm755 bin/$(BINARY) $(DESTDIR)$(BINDIR)/$(BINARY)

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/$(BINARY)

install-service: install
	install -Dm644 systemd/$(SERVICE) $(DESTDIR)$(UNITDIR)/$(SERVICE)
	systemctl daemon-reload
	systemctl enable --now $(SERVICE)

uninstall-service:
	-systemctl disable --now $(SERVICE)
	rm -f $(UNITDIR)/$(SERVICE)
	systemctl daemon-reload
