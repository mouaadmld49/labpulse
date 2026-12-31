COMPOSE = docker compose --env-file .env -f deploy/compose.yaml
SQLC = go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0
GOLANGCI = go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
GOVULNCHECK = go run golang.org/x/vuln/cmd/govulncheck@v1.11.0

.PHONY: help dev admin room agent key devices revoke simulate stop logs test e2e lint audit generate build package signing-key kit

help: ## Affiche cette aide
	@grep -E '^[a-z0-9]+:.*##' $(MAKEFILE_LIST) | sed -E 's/:.*## /\t/' | expand -t 12

dev: ## Lance la base, le serveur et l'interface
	@sh deploy/init-env.sh
	$(COMPOSE) up --build --detach --wait
	@. ./.env; echo; echo "LabPulse est prêt : https://$$LABPULSE_HOST:$$LABPULSE_HTTPS_PORT"

admin: ## Crée un administrateur : make admin email=... name="..."
	$(COMPOSE) exec server /server create-admin -email "$(email)" -name "$(name)"

room: ## Crée une salle : make room code=S1 name="Salle 1"
	$(COMPOSE) exec server /server add-room -code "$(code)" -name "$(name)"

agent: ## Fabrique l'agent Windows et Linux dans bin/ (Docker suffit)
	docker build $(BUILD_EXTRA) -f deploy/server.Dockerfile --target agents --output bin .

uses ?= 1
key: ## Donne une clé d'installation : make key uses=30
	@$(COMPOSE) exec server /server enroll-token -uses $(uses)

devices: ## Affiche les postes et leur dernier contact
	@$(COMPOSE) exec server /server devices

revoke: ## Refuse un poste volé ou copié : make revoke code=S1-PC07
	@$(COMPOSE) exec server /server revoke -code "$(code)"

n ?= 100
scenario ?= normal
duration ?= 0
rooms ?= 4
simulate: ## Lance de faux postes : make simulate n=100 rooms=4 scenario=all duration=10m
	@$(COMPOSE) --profile simulator build simulator
	@KEY=$$($(COMPOSE) exec -T server /server enroll-token -uses $(n) -quiet) && \
	$(COMPOSE) --profile simulator run --rm simulator -server https://localhost -key "$$KEY" \
		-state /state -devices $(n) -rooms $(rooms) -scenario $(scenario) -duration $(duration)

stop: ## Arrête tout, sans effacer les données
	$(COMPOSE) --profile simulator down

logs: ## Affiche les journaux
	$(COMPOSE) logs --follow --tail 100

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

test: web/node_modules ## Tests du serveur (Docker nécessaire) et de l'interface
	go test ./...
	cd web && npm test

e2e: web/node_modules ## Parcours complets dans un navigateur, sur une installation temporaire
	sh deploy/e2e.sh

SIGNING_KEY = $(or $(LABPULSE_SIGNING_KEY),$(HOME)/.labpulse/signing.key)
signing-key: ## Crée la clé qui signe les agents, une seule fois
	docker build $(BUILD_EXTRA) -f deploy/server.Dockerfile --target tools --output bin/tools .
	bin/tools/release keygen -key "$(SIGNING_KEY)" -public internal/agent/update/public.key
	@echo "Clé créée dans $(SIGNING_KEY) : copie-la sur une clé USB rangée en lieu sûr."
	@echo "Enregistre maintenant internal/agent/update/public.key dans Git."

kit: ## Prépare tout pour la clé USB, avec des questions simples
	@sh deploy/prepare.sh

package: ## Prépare la clé USB d'installation dans dist/ : make package ubuntu=26.04
	UBUNTU="$(or $(ubuntu),26.04)" sh deploy/package.sh

lint: web/node_modules ## Vérifie le format et la qualité du code
	$(GOLANGCI) run ./...
	cd web && npm run typecheck && npm run lint

audit: web/node_modules ## Cherche les failles connues dans les dépendances
	$(GOVULNCHECK) ./...
	cd web && npm audit

generate: web/node_modules ## Régénère le code SQL et le client de l'API
	$(SQLC) generate
	cd web && npm run generate

build: ## Compile tout pour Linux et Windows dans bin/
	for os in linux windows; do \
		ext=$$([ $$os = windows ] && echo .exe); \
		CGO_ENABLED=0 GOOS=$$os GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/$$os/ ./cmd/server ./cmd/simulator && \
		CGO_ENABLED=0 GOOS=$$os GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/$$os/labpulse-agent$$ext ./cmd/agent || exit 1; \
	done
