BINARY   := workstation-monitor
IMAGE    := workstation-monitor:latest
PREFIX   ?= /usr/local
BINDIR   := $(PREFIX)/bin
UNITDIR  := /etc/systemd/system
SERVICE  := workstation-monitor.service
TUI      := fleet-tui

.PHONY: build run tui run-tui test vet fmt docker-build clean install uninstall install-service uninstall-service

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
