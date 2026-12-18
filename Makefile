.DEFAULT_GOAL := help
ENV_FILE ?= .env
-include $(ENV_FILE)

DOCKER_CONTEXT ?= razcloud
DOCKER_CLI ?= docker
STACK_NAME ?= razzie-cloud
BROKER_AUTH_MODE ?= token
BROKER_DEPLOYMENT_ID ?= razzie-cloud-production
BROKER_CLIENTS_FILE ?= ./broker-clients.yml
BROKER_ORIGIN ?= https://database-broker:8443
BROKER_CA_FILE ?= ./pki/broker-ca.pem
BROKER_TLS_CERT_FILE ?= ./pki/broker.pem
BROKER_TLS_KEY_SECRET ?= broker_tls_key
DEPLOY_TIMEOUT ?= 300
export DOCKER_CONTEXT STACK_NAME DOMAIN
export DOCKER_CLI
export DATABASE_BROKER_IMAGE_TAG ACCESS_GATEWAY_IMAGE_TAG FILES_IMAGE_TAG NOTES_IMAGE_TAG CHESS_IMAGE_TAG SUDOKU_IMAGE_TAG GOMOKU_IMAGE_TAG USERKV_IMAGE_TAG PLANNER_IMAGE_TAG DEVTOOLS_IMAGE_TAG COLLECTIONS_IMAGE_TAG WATCHTOWER_IMAGE_TAG
export COLLECTIONS_MAX_ROWS COLLECTIONS_MAX_COLLECTIONS COLLECTIONS_MAX_JOINS COLLECTIONS_MAX_OWNER_BYTES
export COLLECTIONS_INGEST_PORT COLLECTIONS_INGEST_CLIENTS
export WATCHTOWER_COLLECTIONS_ORIGIN WATCHTOWER_COLLECTIONS_INGEST_ORIGIN
export WATCHTOWER_TELEGRAM_ENABLED WATCHTOWER_ELIGIBILITY_ENABLED WATCHTOWER_SCHEDULING_ENABLED WATCHTOWER_ELIGIBILITY_SUBNET
export WATCHTOWER_ELIGIBILITY_TOKEN_SECRET
export DEVTOOLS_DNS_DOH_URL
export LANDING_IMAGE_TAG LANDING_APPS_FILE
export CHESS_BOT_QUEUE_SIZE
export RAZCHESS_IMAGE_TAG UUID_SERVER_IMAGE_TAG GEOIP_SERVER_IMAGE_TAG HUES_IMAGE_TAG
export POSTGRES_IMAGE_TAG VALKEY_IMAGE_TAG WHOAMI_IMAGE_TAG
export CADDY_IMAGE CADDY_CACHE_DIR CADDY_STATIC_CACHE_POLICY
export NATS_IMAGE_TAG NATS_IDENTITY_DIR
export POSTGRES_VOLUME_TARGET POSTGRES_BACKUP_DIR POSTGRES_UPGRADE_TIMEOUT POSTGRES_UPGRADE_IMAGE
export DOZZLE_IMAGE_TAG CAST_SHARE_TTL MAX_UPLOAD_BYTES
export PROMETHEUS_IMAGE_TAG GRAFANA_IMAGE_TAG

.PHONY: help config deploy config-extra deploy-extra broker-pki postgres-upgrade

help:
	@printf '%s\n' 'Copy .env.example to .env and choose published service tags.' 'make broker-pki  Prepare a dedicated internal CA and broker TLS secret' 'make postgres-upgrade  Back up and upgrade PostgreSQL with Caddy offline' 'make config  Validate and render the Swarm stack' 'make deploy  Create missing secrets and deploy the core stack' 'make config-extra  Validate extra/*.yml offline' 'make deploy-extra  Fetch broker credentials and deploy extra/*.yml'

broker-pki:
	bash ./deploy.sh --pki

postgres-upgrade:
	bash ./deploy.sh --postgres-upgrade

config:
	bash ./deploy.sh --check

deploy:
	bash ./deploy.sh

export NOTES_S3_ALLOWED_PRIVATE_ENDPOINTS NOTES_S3_ALLOW_HTTP NOTES_SCAN_INTERVAL NOTES_INDEX_WORKERS

export BROKER_AUTH_MODE BROKER_DEPLOYMENT_ID BROKER_CLIENTS_FILE BROKER_ORIGIN
export BROKER_CA_FILE BROKER_TLS_CERT_FILE BROKER_TLS_KEY_SECRET DEPLOY_TIMEOUT
export BROKER_CA_KEY_FILE

export BROKER_FETCH_IMAGE

config-extra:
	bash ./deploy.sh --extra --check

deploy-extra:
	bash ./deploy.sh --extra
