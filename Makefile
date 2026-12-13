BINARY := bin/golaga
PKG := ./cmd/golaga

.PHONY: build run test fmt vet tidy clean

build:
	go build -o $(BINARY) $(PKG)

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
