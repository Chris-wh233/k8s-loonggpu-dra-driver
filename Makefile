export CGO_ENABLED=0
export GOFLAGS=-buildvcs=false -mod=vendor
IMAGE ?= k8s-loonggpu-dra-driver:v1.0.0

.PHONY: build test image
build:
	go build -trimpath -ldflags="-s -w" -o bin/ ./cmd/...
test:
	go test ./...
	go vet ./...
image: build
	python3 scripts/image.py $(IMAGE)
