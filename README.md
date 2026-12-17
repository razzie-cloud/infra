# Razzie Cloud infrastructure

Deploy the Razzie Cloud platform with Docker Swarm and Caddy-managed HTTPS. The stack
includes access-gateway for passkey sign-in, database-broker for provisioning,
Files for S3 storage, Notes for Markdown and search, Chess for private matches and
puzzles, Sudoku for private games and puzzle collections, PostgreSQL, Valkey, NATS JetStream,
administrator-only Dozzle logs and Grafana metrics, Prometheus, and a whoami demo.
Public RazChess, UUID, GeoIP and
0x40hues definitions live separately in `extra/`. Optional
[NixOS configuration](nixos/README.md) prepares the host.

To explore the platform on your own machine first, use the
[Razzie Cloud local demo](https://github.com/razzie-cloud/.github#try-it-locally).

The public [landing page](https://github.com/razzie-cloud/landing) is served at `razzie.cloud`, with
links to GitHub, Files, Notes, Chess, Sudoku, Logs, and sign-in. Its page and assets are embedded in a
standalone Go HTTP service image; build and publish it before the first deployment
and after page changes.

## Caddy metrics

Open `https://metrics.<DOMAIN>` with a gateway administrator account for the
provisioned English/Hungarian Caddy dashboards. Prometheus collects per-host
metrics privately every 30 seconds and retains up to 15 days. Select
`PROMETHEUS_IMAGE_TAG` and `GRAFANA_IMAGE_TAG` from `.env.example`; parent
`make latest-tags` fills missing selections while preserving overrides.
Docker automatically creates both data volumes on deployment; no remote host
directories or manual volume creation are needed. See
[metrics operations](docs/operations.md#caddy-usage-metrics) for resource limits,
storage headroom, placement and configuration updates.

## First deployment

You need an initialized Docker Swarm, a Docker context pointing at it, Docker
Compose, Go 1.27, Bash, and Make. Point DNS at the ingress host and allow ports 80/443.
The default context is `razcloud` and stack name is `razzie-cloud`.

```sh
git clone https://github.com/razzie-cloud/infra.git
cd infra
cp .env.example .env
```

Set the nine platform service image tags in `.env` to published releases. Keep
image selections in this ignored file. In the parent checkout, `make latest-tags`
selects stable tags for the gateway, broker, Files, Notes, Chess, Sudoku and landing.
It also sets `CADDY_IMAGE` to the newest infra release available in GHCR.
Confirm the application images are published before deploying. See the
landing [build instructions](https://github.com/razzie-cloud/landing#releases).
For standalone infra, set `CADDY_IMAGE` to a published build. Swarm creates the cache
volume on the ingress manager. [Static asset caching](docs/operations.md#static-asset-caching)
RazChess, UUID, GeoIP and 0x40hues use fixed defaults in `extra/*.yml`; their
image tag variables in `.env.example` allow explicit overrides and are left
unchanged by `make latest-tags`.

By default, the stack uses `razzie.cloud`, `auth.razzie.cloud`, `files.razzie.cloud`,
`metrics.razzie.cloud`, `home.razzie.cloud`, `notes.razzie.cloud`, `shared-notes.razzie.cloud`, `shared-files.razzie.cloud`, `logs.razzie.cloud`, `whoami.razzie.cloud`,
`chess.razzie.cloud`, `shared-chess.razzie.cloud`, `sudoku.razzie.cloud`, `razchess.razzie.cloud`, `uuid.razzie.cloud`, `geoip.razzie.cloud`, and `hues.razzie.cloud`.
Set `DOMAIN=example.com` in `.env` to use another base hostname (no scheme, port,
or trailing slash). It defaults to `razzie.cloud` and updates all Caddy host labels,
service origins, the passkey relying-party ID, the gateway allowlist, and homepage
links and metadata. Point the apex and listed subdomains at your ingress host.
The sharing hostname stays separate from management and outside the gateway
allowlist. You can also override it with `make config DOMAIN=example.com` or
`make deploy DOMAIN=example.com`. Set `DOCKER_CONTEXT` in `.env` for your Swarm.

Before deployment, select a published `NOTES_IMAGE_TAG` and a landing image supporting app configuration.
The provided `landing-apps.json` lists Files, Notes, Chess, Sudoku, and administrator-only Logs and Metrics. Notes users add their own S3 connections and
optionally encrypted bucket/prefix notebooks in the Storage UI, following Files;
there are no Notes-specific provider Docker secrets or credential environment
variables. PostgreSQL stores durable connections and crypt passwords alongside
the rebuildable content index. Preserve database backups, gateway identities,
crypt recovery downloads and S3 content. Optional NOTES_S3_* settings only govern
operator-managed egress exceptions. `make latest-tags` requires a stable release
tag for each platform service and a published Caddy build. See
[Notes](https://github.com/razzie-cloud/notes#readme) for setup and recovery.

Run from this directory:

```sh
make config   # Validate configuration without deploying
make deploy   # Prepare scoped secrets, validate TLS and roll out the core stack
make config-extra  # Validate all extra app YAMLs offline
make deploy-extra  # Fetch broker connection strings and deploy extra apps
```

The extra target discovers every `extra/*.yml` and `extra/*.yaml` file. Deploy the
core first: extras reuse its private networks, broker policy and scoped tokens.
They retain their existing service names in the same stack. Neither target prunes
services or updates services belonging to the other target. Moving existing apps
requires no removal or data migration; run `make deploy-extra` to update them.
See [extra app configuration](docs/operations.md#extra-apps) for Redis/PostgreSQL
environment bindings and adding another app. No adapter images are needed.

For a brand new deployment, `make broker-pki` prepares a dedicated internal CA,
broker certificate and Swarm TLS secret (Go 1.27 required). It
reuses existing inputs without rotating them; keep the ignored CA private key
secure for renewal. An existing operator PKI can also supply these inputs.
Before secure deployment, prepare the PKI described in
[scoped broker deployment](docs/broker-authentication.md).
Token mode is the default. `make deploy` prepares Swarm-only keys and per-app tokens,
performs staged migration for an existing tokenless stack, and checks convergence.
The guide covers explicit none mode, rotation, revocation and recovery.
Set `NATS_IMAGE_TAG`; `make deploy` prepares the private NATS identity.
See [NATS JetStream setup](docs/operations.md#nats-jetstream).

Gateway, broker, Files, Notes, Chess and Sudoku run two replicas each. Chess stores all
match/guest/view state and puzzle progress in PostgreSQL; no sticky routing or
Chess Valkey database is needed. Its first release requires the explicit
[legacy cutover and rollback procedure](docs/operations.md#chess-cutover-and-rollback).
Sudoku backs random games and collection attempts with PostgreSQL. See
[Sudoku release preparation](docs/operations.md#sudoku-release).

Chess's release workflow also publishes `ghcr.io/razzie-cloud/chess-bot`
with the same `CHESS_IMAGE_TAG`. Publish both images before deploying a bot-capable
release. The core stack runs one private worker with a bounded queue and a hard
1.25 CPU / 512 MiB limit. `make deploy` automatically creates or reuses the
`chess_bot_token` Docker secret and mounts it into both services; no raw bot token
goes in `.env`. `CHESS_BOT_QUEUE_SIZE` optionally changes the default capacity of
eight jobs. See [bot worker operations](docs/operations.md#chess-bot-worker).

On first start, read the gateway's `bootstrap.token_created` log event and use its
`bootstrap_token` at your auth URL to create the administrator and enroll a passkey.
Open your Files URL to connect S3 storage. Back up PostgreSQL: it contains accounts,
configuration, S3 credentials, and crypt recovery passwords; file contents remain in S3.

See [operations](docs/operations.md) for environment overrides, routing, Dozzle,
and upgrade details, or [AGENTS.md](AGENTS.md) for deployment invariants and checks.

For a PostgreSQL major upgrade, use `make postgres-upgrade` after selecting the
destination image and volume mount in `.env`. It takes Caddy offline, downloads
a verified cold volume archive, upgrades PostgreSQL and restores ingress after
a SQL readiness check. Read the [upgrade and recovery procedure](docs/operations.md#postgresql-major-upgrade)
before running it; a normal deployment does not migrate database files.

Card translations live in each app's `translations` language map in the config,
with English base names/descriptions as fallback. New cards/languages require no
bundled card catalog changes. Config language keys are BCP 47 tags. The bilingual
app-list revision uses `landing_apps_v14` in its declaration and service reference.

The landing app list is a Docker config sourced from `LANDING_APPS_FILE`
(default `./landing-apps.json`). The example lists Files, Notes, Chess, Sudoku, Logs and Metrics; use an empty
`apps` array for Sign in alone. See the [landing config reference](https://github.com/razzie-cloud/landing#configuration)
for fields and icon presets. Editing a Docker config requires a new config name
for an existing Swarm deployment; update both its declaration and service reference
before deploying another changed file. Logs and Metrics appear only
in signed-in administrators’ Administration section;
gateway admin authorization continues to protect access to Dozzle.
`DOMAIN` also supplies Home as `LANDING_ORIGIN` to Files, Notes, Chess and Sudoku. Gateway
uses the public apex for `LANDING_ORIGIN` and Home for `HOME_ORIGIN`, so its logo
returns signed-out visitors to the public landing page.

One landing service uses `PAGE_MODE=both`, `ACCESS_GATEWAY_URL` and a shared
app-list Docker config to serve the public apex and authenticated `home.<DOMAIN>`
by original Host on port 8080. Caddy's two site blocks use the same upstream;
Home HTML and callbacks use ordered identity stripping, gateway forward auth
and verified header copying, with no URI rewriting. Bundled assets can use
the opt-in public asset route. Home verifies PASETO request identity and
renders a personal welcome plus gateway device/session links; health probes use
the private port.
Gateway `HOME_ORIGIN` makes Home the direct sign-in destination while pending
app SSO flows retain their return destination. Files, Notes, Chess and Sudoku use Home for
`LANDING_ORIGIN`; Gateway uses the public apex when signed out and HOME_ORIGIN
when signed in. The apex stays public. Publish gateway/landing images supporting
combined hostname routing and create Home DNS before rollout.
Both pages share startup/restart availability: failed startup key discovery
restarts the combined service. When upgrading from two services, explicitly
remove the obsolete `<stack>_home` service after rollout; deployment does not
prune removed services automatically.

Planner is a private first-party app at `planner.<DOMAIN>`, using
`PLANNER_IMAGE_TAG` and the `postgres/planner` broker grant. Publish its component
commit and GHCR image before selecting that tag or deploying. Two replicas share
revision-checked PostgreSQL boards. Its source is in the parent `planner/`
submodule; see the service reference there. The updated landing list uses the
new Docker config name `landing_apps_v7` so existing deployments can replace it.

Dev Tools runs at `devtools.<DOMAIN>` with two stateless replicas and
`DEVTOOLS_IMAGE_TAG`. It verifies Gateway identity and needs no broker grant or
persistent app volume. Set optional `DEVTOOLS_DNS_DOH_URL` for a compatible HTTPS
JSON DoH resolver. Publish the component image before selecting its tag. The
app-list change uses `landing_apps_v8`; no rollout is implied by source changes.

## Collections

Collections runs two replicas at `collections.<DOMAIN>` with signed Gateway identity,
its scoped `postgres/collections` broker grant and `COLLECTIONS_IMAGE_TAG`. Its entire
PostgreSQL database is authoritative and needs backup. No S3, cache or queue is
required. The localized productivity card uses app-list config `landing_apps_v14`.

Collections is registered as an independent parent submodule. Publish its image
and the compatible Landing image before deployment.
Gateway's origin allowlist enumerates the known protected apps, including
Collections. Add custom protected app origins explicitly; the old domain wildcard
has been removed. Source/config changes do not update a running stack.

## Watchtower

Two Watchtower replicas at `watchtower.<DOMAIN>` use WATCHTOWER_IMAGE_TAG and
the scoped postgres/watchtower grant. The Utilities card uses landing_apps_v14.
Publish the service and Landing images before rollout. Back up its full database.
Only synchronous manual observations are supported. Verify outbound network
restrictions for public HTTPS requests before deployment. Scheduling requires a
reviewed private Gateway eligibility contract before background work is enabled.

Manual Watchtower-to-Collections ingestion is optional and disabled by default.
Enable both settings per app only after compatible images are published; follow
[the trust, rollout and restore instructions](docs/operations.md#manual-watchtower-ingestion).
The private HTTP listener has no published port or proxy route.

## UserKV

Set `USERKV_IMAGE_TAG` to a published release. Two private replicas share the
`postgres/userkv` broker grant and verify existing Gateway assertions. The
`home-userkv` network lets Home reach UserKV without joining the database
network. There is no public route or port. Back up the entire database before
upgrades. Keep origin names stable because they identify writers and readers.
