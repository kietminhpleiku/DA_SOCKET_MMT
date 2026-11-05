BIN := bin/chat
GO  ?= go

.PHONY: build run test race vet fmt cross run3 clean

build:
	$(GO) build -o $(BIN) ./cmd/chat

run: build
	./$(BIN) --name $(NAME)

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

cross:
	GOOS=linux   GOARCH=amd64 $(GO) build -o bin/chat-linux-amd64 ./cmd/chat
	GOOS=windows GOARCH=amd64 $(GO) build -o bin/chat-windows-amd64.exe ./cmd/chat
	GOOS=darwin  GOARCH=arm64 $(GO) build -o bin/chat-darwin-arm64 ./cmd/chat

run3:
	./scripts/run3.sh

clean:
	rm -rf bin
