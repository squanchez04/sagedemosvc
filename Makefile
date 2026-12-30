run:
	set -a; [ ! -f .env ] || . ./.env; set +a; go run .

test:
	go test -race -timeout 30s ./...

.PHONY: run test
