.PHONY: dev-backend dev-frontend test build build-linux-amd64 build-linux-arm64 clean

BINARY_NAME := sun-looking-glass

dev-backend:
	cd backend && go run ./cmd/server -listen 127.0.0.1:8080

dev-frontend:
	cd frontend && npm run dev

test:
	cd backend && go test -v ./...

build:
	cd frontend && npm run build
	cd backend && go build -trimpath -ldflags="-s -w" -o $(BINARY_NAME) ./cmd/server

build-linux-amd64:
	cd frontend && npm run build
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-linux-amd64 ./cmd/server

build-linux-arm64:
	cd frontend && npm run build
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-linux-arm64 ./cmd/server

clean:
	rm -f backend/$(BINARY_NAME)
	rm -rf dist
