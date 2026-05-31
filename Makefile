.PHONY: build run test migrate-up migrate-down

build:
	go build -o bin/pronal ./cmd/web

run:
	go run ./cmd/web

test:
	go test ./...

migrate-up:
	migrate -path migrations -database "$$DATABASE_URL" up

migrate-down:
	migrate -path migrations -database "$$DATABASE_URL" down

lint:
	go vet ./...

clean:
	rm -rf bin/
