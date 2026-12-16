export CGO_ENABLED=0
export GOFLAGS=-buildvcs=false -mod=vendor
IMAGE ?= localhost/loonggpu-dra:dev

.PHONY: build test image
build:
	go build -trimpath -ldflags="-s -w" -o bin/ ./cmd/...
test:
	go test ./...
	go vet ./...
image: build
	python3 scripts/image.py $(IMAGE)
