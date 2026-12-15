PREFIX ?= $(HOME)/.local
BIN = paku

all: build

build:
	CGO_ENABLED=0 go build -trimpath -o $(BIN) ./cmd/paku

test:
	go test -race -v ./...

check-ui: build
	./$(BIN) --check

install: build
	install -Dm755 $(BIN) $(DESTDIR)$(PREFIX)/bin/$(BIN)

clean:
	rm -rf $(BIN) bin/
