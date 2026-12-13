BINARY := bin/golaga
PKG := ./cmd/golaga
VERSION ?= dev

.PHONY: build run test fmt vet tidy clean

build:
	go build -ldflags="-X main.version=$(VERSION)" -o $(BINARY) $(PKG)

run: build
	./$(BINARY)

test:
	go test -v ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin
