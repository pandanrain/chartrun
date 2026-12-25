.PHONY: tidy build build-pro web-build test vet fmt seed-demo clean

BIN_DIR := bin
BINARY := $(BIN_DIR)/chartrun

tidy:
	go mod tidy

web-build:
	cd web && npm install && npm run build

build:
	mkdir -p $(BIN_DIR)
	CGO_ENABLED=1 go build -o $(BINARY) ./cmd/chartrun

build-pro:
	mkdir -p $(BIN_DIR)
	CGO_ENABLED=1 go build -tags pro -o $(BINARY)-pro ./cmd/chartrun

test:
	go test -v -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd ee internal web

seed-demo:
	python3 scripts/seed_demo.py .chartrun/demo_ecommerce.db

clean:
	rm -rf $(BIN_DIR)
