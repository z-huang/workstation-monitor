BINARY   := workstation-monitor
IMAGE    := workstation-monitor:latest
PREFIX   ?= /usr/local
BINDIR   := $(PREFIX)/bin
UNITDIR  := /etc/systemd/system
SERVICE  := workstation-monitor.service

.PHONY: build run test vet fmt docker-build clean install uninstall install-service uninstall-service

build:
	go build -o bin/$(BINARY) ./cmd/workstation-monitor

run: build
	./bin/$(BINARY)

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
