.PHONY: dev seed build test clean docker-build

APP_NAME := dermlog
BIN := ./$(APP_NAME)

dev:
	go run ./cmd/server

seed:
	go run ./cmd/seed --reset

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/server

test:
	go vet ./...
	go test -v -race ./...

clean:
	rm -f $(BIN) coverage.out

docker-build:
	docker build -t $(APP_NAME):latest .
