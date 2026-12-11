.PHONY: all test
all:
	go build -buildvcs=false -o bin/radxa-files ./cmd/radxa-files
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -o bin/radxa-files-server ./cmd/radxa-files-server
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -o bin/radxa-files-web ./cmd/radxa-files-web
test:
	go test ./...
	go vet ./...
