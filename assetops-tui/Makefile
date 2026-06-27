BINARY      := assetops
CMD         := ./cmd/assetops
QUERY       ?=
OLLAMA_MODEL ?= llama3.1:8b
STACK_OP    ?= ps

.PHONY: build install run tui deps chat models stack pull-model smoke init

build:
	go build -o $(BINARY) $(CMD)

install:
	go install $(CMD)

run: build
	./$(BINARY) tui

deps:
	go mod tidy
	go mod download

# shorthand aliases
tui: run

chat: build
	@if [ -n "$(QUERY)" ]; then \
		./$(BINARY) chat "$(QUERY)"; \
	else \
		read -rp 'Query: ' q; ./$(BINARY) chat "$$q"; \
	fi

models: build
	./$(BINARY) models

stack: build
	./$(BINARY) stack $(STACK_OP)

pull-model: build
	./$(BINARY) pull "$(OLLAMA_MODEL)"

smoke: build
	./$(BINARY) smoke

init: build
	./$(BINARY) init