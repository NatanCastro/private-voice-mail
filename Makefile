# Commands for the whole project in Docker. ENV is dev (default) or prod.
ENV ?= dev
BACKUP_DIR ?= backups

ifeq ($(ENV),dev)
COMPOSE = docker compose -f docker-compose.yaml -f docker-compose.dev.yaml
else ifeq ($(ENV),prod)
COMPOSE = docker compose --env-file .env.prod -f docker-compose.yaml -f docker-compose.prod.yaml
else
$(error ENV must be dev or prod, not "$(ENV)")
endif

.DEFAULT_GOAL := help
.PHONY: help check env setup build upgrade dev up down logs ps backup restore claim-audios reset-password

help: ## Show this list
	@echo 'Usage: make <command> [ENV=dev|prod]'
	@echo
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  %-16s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

check:
	@docker info >/dev/null 2>&1 || { echo 'Docker is not installed, not running, or you have no permission to use it' >&2; exit 1; }
	@docker compose version >/dev/null 2>&1 || { echo 'Docker Compose is not installed' >&2; exit 1; }

env: check
ifeq ($(ENV),prod)
	@./scripts/create-prod-env.sh '$(DOMAIN)'
endif

setup: env ## Build everything and prepare the database. The first time in prod, add DOMAIN=your.domain
	@$(MAKE) --no-print-directory build upgrade
	@echo
ifeq ($(ENV),prod)
	@echo 'Ready. Start it with: make up ENV=prod'
else
	@echo 'Ready. Start it with: make dev'
endif

build: check ## Build the images
	$(COMPOSE) build

upgrade: check ## Bring the database to the current version, keeping its data. Stops the API
	$(COMPOSE) stop api
	$(COMPOSE) up -d --wait database
	$(COMPOSE) exec -T database psql -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -U user -d audio_mail < backend/sql/upgrade.sql

dev: check ## Run in this terminal, reloading when the code changes (dev only)
ifneq ($(ENV),dev)
	$(error "make dev" is only for ENV=dev; use "make up ENV=$(ENV)")
endif
	$(COMPOSE) up --build --watch

up: check ## Run in the background
	$(COMPOSE) up -d --build

down: check ## Stop and remove the containers. The data is kept
	$(COMPOSE) down

logs: check ## Follow the logs. For one service: make logs SERVICE=stt
	$(COMPOSE) logs -f --tail 100 $(SERVICE)

ps: check ## Show the state of the services
	$(COMPOSE) ps

backup: check ## Save the accounts and audios in backups/. With KEEP=7, delete all but the 7 newest
	@COMPOSE='$(COMPOSE)' ENV=$(ENV) BACKUP_DIR='$(BACKUP_DIR)' KEEP='$(KEEP)' ./scripts/backup.sh

restore: check ## Replace the accounts and audios with a backup: FILE=backups/<backup>.tar.gz
	@COMPOSE='$(COMPOSE)' ENV=$(ENV) BACKUP_DIR='$(BACKUP_DIR)' CONFIRM='$(CONFIRM)' ./scripts/restore.sh '$(FILE)'

claim-audios: check ## Give the audios without an owner to an account: EMAIL=you@example.com
	@test -n '$(EMAIL)' || { echo 'Missing EMAIL=you@example.com' >&2; exit 1; }
	$(COMPOSE) exec api /server claim-audios '$(EMAIL)'

reset-password: check ## Change the password of an account: EMAIL=you@example.com
	@test -n '$(EMAIL)' || { echo 'Missing EMAIL=you@example.com' >&2; exit 1; }
	$(COMPOSE) exec api /server reset-password '$(EMAIL)'
