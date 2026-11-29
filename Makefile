.PHONY: web build build-linux test lint docker clean

BINARY_NAME := sealo
BIN_DIR := bin

web:
	pnpm --dir web install --frozen-lockfile
	pnpm --dir web build
	@touch web/dist/.keep

build: web
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN_DIR)/$(BINARY_NAME) ./cmd/sealo

build-linux: web
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o $(BIN_DIR)/$(BINARY_NAME)-linux-amd64 ./cmd/sealo

test:
	CGO_ENABLED=0 go test -count=1 ./...

lint:
	CGO_ENABLED=0 go vet ./...
	pnpm --dir web exec tsc --noEmit

docker:
	docker compose up -d --build

clean:
	rm -rf $(BIN_DIR) web/dist/*
	@touch web/dist/.keep
