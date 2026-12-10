# device-exporter-for-sail image build/push and development gates.
IMG ?= ghcr.io/flytiger-eco/device-exporter-for-sail
VERSION ?= v0.1.0
TAG ?= $(VERSION)

.PHONY: build
build:
	docker build --rm -t $(IMG):$(TAG) .

.PHONY: push
push:
	docker push $(IMG):$(TAG)

.PHONY: test
test:
	CGO_ENABLED=1 go test -race -count=1 ./...

.PHONY: vet
vet:
	CGO_ENABLED=1 go vet ./...

.PHONY: lint
lint:
	golangci-lint run ./...

.PHONY: fmt
fmt:
	gofmt -w .
	goimports -local github.com/flytiger-eco/device-exporter-for-sail -w .
