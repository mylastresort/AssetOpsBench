SHELL       := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

OLLAMA_MODEL ?= llama3.1:8b
MODEL_ID     ?= litellm_proxy/llama3.1:8b
AGENT        ?= plan-execute
AGENT_FLAGS  ?= --show-trajectory

ENV := set -a; source .env; set +a

TUI_DIR ?= assetops-tui
TUI_BIN ?= $(TUI_DIR)/assetops

# Delegate to the TUI's own Makefile; pass QUERY through for tui-chat
TUI := $(MAKE) -C "$(TUI_DIR)" --no-print-directory

.PHONY: help up down stop pause unpause ps pull ask examples smoke sync \
        tui-build tui-install tui tui-chat tui-stack-up tui-stack-ps \
        tui-models tui-pull tui-smoke tui-init


help:
	@printf '%s\n' \
		'AssetOpsBench' \
		'' \
		'  make up / down / stop / pause / unpause / ps   Stack lifecycle' \
		'  make pull [OLLAMA_MODEL=...]                     Swap Ollama model' \
		'' \
		'  make ask [AGENT=...] [MODEL_ID=...] [AGENT_FLAGS=...]' \
		'  make ask-plan-execute / ask-claude-agent / ask-openai-agent' \
		'  make ask-deep-agent / ask-stirrup-agent / ask-opencode-agent' \
		'  make ask-direct-llm-agent' \
		'  make examples                                  Show canned queries' \
		'' \
		'  make smoke                                     Ping LiteLLM proxy' \
		'  make sync                                      Sync deps (host dev only)' \
		'' \
		'── TUI (assetops) ──────────────────────────────────────────────────────' \
		'  make tui-build                                 Build assetops binary' \
		'  make tui-install                               Install to $$GOPATH/bin' \
		'  make tui                                       Launch full TUI' \
		'  make tui-chat [Q="..."]                        Streaming chat, no TUI' \
		'  make tui-models                                List installed Ollama models' \
		'  make tui-pull [OLLAMA_MODEL=...]               Pull model with progress bar' \
		'  make tui-stack-up / tui-stack-ps               Stack via TUI CLI' \
		'  make tui-smoke                                 Ping proxy via TUI CLI' \
		'  make tui-init                                  Write default TUI config'


# ── Stack ──────────────────────────────────────────────────────────────────────

up:
	@docker compose up -d

down:
	@docker compose down

stop:
	@docker compose stop

pause:
	@docker compose pause

unpause:
	@docker compose unpause

ps:
	@docker compose ps

pull:
	@docker compose exec -T ollama ollama pull "$(OLLAMA_MODEL)"


# ── Agents ─────────────────────────────────────────────────────────────────────

ask:
	@$(ENV); \
	read -rp 'Query: ' q; \
	uv run $(AGENT) --model-id "$(MODEL_ID)" $(AGENT_FLAGS) "$$q"

ask-%:
	@$(MAKE) --no-print-directory ask AGENT=$*

examples:
	@printf '%s\n' \
		'What sensors are on Chiller 6?' \
		'Is LSTM model supported in TSFM?' \
		'Get the work order of equipment CWC04013 for year 2017.' \
		'List all failure modes of asset Chiller.'


# ── TUI — delegated to $(TUI_DIR)/Makefile ────────────────────────────────────

tui-build:
	@$(TUI) build

tui-install:
	@$(TUI) install

tui:
	@$(TUI) run

tui-chat:
	@$(ENV); $(TUI) chat QUERY="$(Q)"

tui-models:
	@$(TUI) models

tui-pull:
	@$(TUI) OLLAMA_MODEL="$(OLLAMA_MODEL)" pull-model

tui-stack-up:
	@$(TUI) stack STACK_OP=up

tui-stack-ps:
	@$(TUI) stack

tui-smoke:
	@$(TUI) smoke

tui-init:
	@$(TUI) init


# ── Dev ────────────────────────────────────────────────────────────────────────

smoke:
	@curl -sf http://localhost:4000/health/liveliness | python3 -m json.tool

sync:
	@UV_CACHE_DIR=/tmp/assetopsbench-uv-cache UV_LINK_MODE=copy uv sync