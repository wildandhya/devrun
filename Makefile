BINARY := devrun
BIN_DIR := bin

.PHONY: build install test vet clean demo

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(BINARY) ./cmd/devrun

install:
	go install ./cmd/devrun

test:
	go test -v -race ./...

vet:
	go vet ./...

demo: build
	./$(BIN_DIR)/$(BINARY) up --web -f devrun.example.toml

clean:
	rm -rf $(BIN_DIR)
