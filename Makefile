.PHONY: tidy run dev test race build package clean

tidy:
	go mod tidy

run:
	go run ./cmd/micros-scan

dev:
	go tool viva dev .

test:
	go test -v ./...

race:
	go test -race ./...

build:
	go tool viva build

package:
	go tool viva package

clean:
	rm -rf build
