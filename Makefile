.PHONY: build run test vet clean

build:
	mkdir -p bin
	go build -trimpath -ldflags "-s -w" -o bin/fileyi ./cmd/fileyi

run:
	go run ./cmd/fileyi

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -rf bin
