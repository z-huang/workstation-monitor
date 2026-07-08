BINARY  := bl505-monitor
IMAGE   := bl505-monitor:latest

.PHONY: build run test vet fmt docker-build clean

build:
	go build -o bin/$(BINARY) ./cmd/bl505-monitor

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
