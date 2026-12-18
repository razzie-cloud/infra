# Infrastructure development guide

## Scope and workflow

- This repository owns the Swarm stack, deployment script, and NixOS host
  configuration. In the Razzie Cloud parent checkout it is a Git submodule with
  its own history; commit infrastructure changes here before updating the
  parent's pinned commit. Keep service source changes in their owning repos.
- Inspect `git status`, staged and unstaged diffs, and untracked files before
  editing. Preserve existing work and keep changes scoped to the task.
- Publishing images, pushing commits, deploying, and changing a live host need
  task authorization. Do not run `deploy.sh`, `docker stack deploy`,
  `nixos-rebuild switch`, or change Docker contexts for routine validation.

## Stack invariants

- `docker-stack.yml` includes core services. Extra apps live in individual
  `extra/*.yml`/`extra/*.yaml` files, discovered by `make config-extra` and
  `make deploy-extra`. Both use the same stack without pruning. Platform
  and third-party image tags are required environment variables. The extra
  RazChess, UUID, GeoIP, and 0x40hues apps use fixed extra YAML defaults with optional overrides;
  `make latest-tags` must not query their remotes or replace those overrides.
  Keep variable names synchronized with `.env.example` and the Makefile exports.
  Store other release selections in ignored `.env`; keep other current versions
  out of stack files and all current versions out of README.md and AGENTS.md.
  Tags match published Git tags exactly,
  including any `v` prefix. Images must be published before deployment; changing
  a service checkout does not publish them.
- PostgreSQL, Valkey, NATS, the broker and the chess bot worker use the `internal` overlay. Gateway, Files, Notes,
  Chess, Sudoku and Planner join `internal` and `web`. Dozzle, whoami and Landing join `web`.
  Caddy uses `web` for core ingress and `extra-web` for all four extra apps.
  Only RazChess and GeoIP also join `internal` among the extras. UUID alone
  joins `uuid-egress` to seed from random.org. Keep `extra-web` internal.
  UserKV uses `internal` and shares
  the private `home-userkv` overlay with Landing. Only Caddy publishes
  ingress ports (80/443). Keep databases and broker APIs private.
- `make postgres-upgrade` is an explicit maintenance operation, never validation.
  It shares the deployment lock, stops Caddy and PostgreSQL, streams a private
  cold archive locally and verifies it before allowing volume mutation. Only
  PostgreSQL is updated; other service specs stay unchanged. Preserve the
  original replica counts and keep ingress closed until SQL readiness succeeds.
  Once migration may have begun, failure keeps PostgreSQL/Caddy stopped and
  requires manual recovery. If the upgrade helper cannot be removed, retain
  the lock. Keep POSTGRES_VOLUME_TARGET synchronized with the chosen image in
  the operator environment; the default preserves the original mount.
  POSTGRES_UPGRADE_IMAGE optionally selects a full migration image reference;
  retain source/destination binary version checks and repository digest pinning
  for custom registries and derive the versioned data directory from the target.
  Run the isolated PostgreSQL helper tests when changing this lifecycle.
- The separate `razzie-cloud/landing` repository owns the homepage image. Build and publish
  `ghcr.io/razzie-cloud/landing` before selecting `LANDING_IMAGE_TAG` in `.env`;
  export it in the Makefile. Parent `make latest-tags` discovers landing releases
  alongside gateway, broker, Files, Notes, Chess, Sudoku and Planner. Swarm serves it at `razzie.cloud`
  without auth.
  The Go HTTP service embeds assets and renders public HTML in memory at startup;
  the same service renders authenticated Home per request. Only page/assets and
  health endpoints are served. Config/source
  stay private, and the container runs as an unprivileged user. Local Compose
  builds the landing submodule with runtime localhost settings. `LANDING_APPS_FILE` supplies the optional JSON app
  list through a Docker config; `landing-apps.json` includes Files, Notes, Chess, Sudoku, Planner, Logs and Metrics.
- Valkey requires 9.1.0+ with database ACLs and runs standalone. Database 0
  stores broker metadata; applications use the other 15 databases. Both AOF
  data and `/data/users.acl` persist in `valkey_data`; use a broker image that
  saves configured ACL files before publishing credentials. Preserve both in
  backups. Initial admin credentials are hashed only on the first volume use.
- NATS runs one private JetStream task. Keep the account resolver and JetStream
  store in `nats_data` with their matching identity files. Mount the operator
  signing seed and broker credentials only in the broker as a Swarm secret.
- Gateway and broker request two replicas. Preserve their shared
  backend configuration; no sticky sessions or application volumes are needed.
  Use images with migration/bootstrap/provisioning coordination. Older images
  need staged initialization; see `docs/operations.md#replicas` for upgrade and
  availability limits. Do not impose distinct-node placement on single-node installations.
- UUID, GeoIP, and 0x40hues retain public routes without forward auth. GeoIP
  receives its own broker-managed Valkey URI through deploy-extra; UUID and
  0x40hues need no database. Preserve external core network references.
- Public RazChess lives in `extra/razchess.yml` at `razchess.<DOMAIN>` without
  forward auth, using its existing `razchess` broker grant and Valkey data.
  Keep one replica because active game sessions are held in memory.
- Chess is a core PostgreSQL-backed service with two replicas and no affinity.
  Every signed-in path uses ordinary gateway forward auth and signed assertions.
  The separate shared-chess host admits only /g, /guest-sessions, /play/*,
  /watch/* and /static/*; all other paths return 404. It ignores identity headers
  and has no authenticated callback route. No Chess Valkey grant is needed.
  RazChess remains hosted separately at razchess.<DOMAIN>. When upgrading from
  its old chess.<DOMAIN> route, deploy extras first to move that hostname
  advertisement before deploying core Chess. Preserve its Valkey data and grant;
  read the cutover/rollback procedure in operations.md.
- The chess bot service is a private core worker built from Chess's `Dockerfile.bot`; its
  `ghcr.io/razzie-cloud/chess-bot` image uses the same `CHESS_IMAGE_TAG` as
  Chess. Both Stockfish and Patricia share one queue. Publish both companion
  images before deployment. Keep one worker replica,
  stop-first updates, 1.25 CPU / 512 MiB limits, the internal-only network and no
  Caddy labels/host ports. `chess_bot_token` is generated/reused by the deploy helper
  and mounted UID/GID 10001, mode 0400 into both services through `BOT_TOKEN_FILE`.
  Never put its raw value in `.env` or rendered configuration. Export
  `CHESS_BOT_QUEUE_SIZE` through Make; retain bot-secret support in broker none mode.
  Read docs/operations.md#chess-bot-worker for endpoint/readiness details.
- Caddy configuration uses service deployment labels. Keep every files management path,
  including `/_auth/callback`, behind forward auth. Strip incoming identity
  headers before authentication and copy verified identity headers from the
  gateway before proxying to files. The separate shared-files host deliberately
  bypasses forward auth for `/s/*` and `/static/*` only, strips identity headers,
  and returns 404 for other paths. Its SHARE_ORIGIN must have a different hostname
  and is not a gateway FORWARD_AUTH_ORIGINS entry.
- Publish Caddy ports 80/443 in host mode to preserve client IPs for GeoIP.
  Public DNS must target the manager running Caddy; other nodes do not accept
  these ports through the Swarm routing mesh. Keep one Caddy task per ingress host.
  Verify application image tags exist in the registry before selecting defaults;
  a Git tag alone does not establish that its container image has been published.
- Dozzle uses a global service with `DOZZLE_MODE=swarm`, local Docker sockets,
  and per-node `dozzle_data` volumes. Its HTTP port must stay private. Every path
  on `logs.razzie.cloud`, including `/_auth/callback`, uses `/forward_auth/admin`.
  Strip incoming `X-Auth-Request-User`, `X-Auth-Request-Name`, and `Remote-*` headers
  before copying verified identity. Keep `DOZZLE_AUTH_HEADER_USER` mapped to the
  gateway UUID header and `DOZZLE_AUTH_HEADER_NAME` to its username header; no
  email is supplied. Keep shell/actions disabled. A read-only socket mount does
  not limit Docker API access. `DOZZLE_IMAGE_TAG` is operator-managed in `.env`.
- Change public DNS, TLS, Caddy host labels, gateway/files `ORIGIN`, files `SHARE_ORIGIN`, gateway
  `RP_ID`, and `FORWARD_AUTH_ORIGINS` together. Gateway trusts private proxy
  ranges because its ports are reachable only through the Docker networks.
  `DOMAIN` (default `razzie.cloud`) drives every public hostname and auth origin;
  export it in the Makefile. The landing image renders links and metadata from
  this setting at startup; preserve local Compose's runtime scheme and port settings.
- Swarm ignores `depends_on`. Preserve restart policies, the broker's bounded
  PostgreSQL connection timeout, and its cached `/readyz` health check on
  `SERVICE_PORT` (default `8080`). Gateway and files inherit `/readyz` probes
  from their images. Broker instance/URI endpoints can provision databases;
  do not use them for probes.
- `deploy.sh` runs from this directory and defaults to context `razcloud` and
  stack `razzie-cloud`. The Makefile loads `.env` (overridable with `ENV_FILE`)
  and exports settings; command-line Make assignments take precedence. The
  script validates configuration before creating missing external
  `postgres_password`, `valkey_password` and `chess_bot_token` secrets and preserves existing ones.
  It passes `--with-registry-auth` so nodes can pull operator-selected private images.
  Do not expose credentials or remove secrets, volumes, or obsolete services incidentally.
- Notes uses two replicas with broker PostgreSQL and River jobs. Users add S3
  connections and optionally rclone-encrypted notebooks through its UI, following
  Files. Connections, mappings and crypt recovery records are durable owner-scoped
  PostgreSQL settings; back them up. Index rows/jobs are derived from S3. No Notes
  provider Docker secrets, credential environment variables or secret volume are
  needed. Export NOTES_IMAGE_TAG and optional egress/queue settings through Make.
  Every Notes path uses /forward_auth, following Files. Notes authorizes all
  app-owned admin actions from the verified signed admin role internally;
  proxy markers and unsigned role headers grant no authority. Strip incoming
  identity before copying verified headers. Keep callbacks protected; landing
  links and the gateway allowlist include Notes origins.
- Files keeps credentials and crypt recovery passwords in its broker-provisioned
  PostgreSQL database. Preserve backups; no files-specific persistent volume or
  secret is required. S3 access uses the web overlay and blocks private endpoints
  by default. For a legacy file-backed deployment, stop old files replicas,
  temporarily mount the old secret volume read-only into one new instance with
  `IMPORT_SECRETS_DIR`, verify import and a database backup, then remove that
  setting and mount. Keep the old volume until verification. See the files
  repository's `docs/reference.md#upgrading-an-existing-file-backed-installation`
  for migration details.

Sudoku uses two replicas and the scoped `postgres/sudoku` broker grant.
The helper mounts the token for UID 10001, rewrites discovery to verified
broker TLS and checks every replica's readiness. All paths on
`sudoku.<DOMAIN>` use ordinary forward auth. Back up the app's PostgreSQL
database to preserve random games and puzzle attempts.

## Verification

- Validate shell changes with `bash -n deploy.sh`.
- Validate stack changes without deployment using `make config` with a populated
  `.env`, or `docker compose --env-file .env -f docker-stack.yml config --quiet`.
  Check required image tags and Make command-line overrides when changing image
  interpolation. Neither check requires a running daemon. For an example-only
  check, supply placeholder service tags through the environment with
  `docker compose --env-file .env.example -f docker-stack.yml config --quiet`.
- For auth/routing changes, inspect generated Caddy configuration and complete
  gateway/browser acceptance checks in an authorized test environment. Live S3
  acceptance uses dedicated disposable credentials and bucket/prefixes.
- Nix validation requires a Nix-capable environment. Full host evaluation also
  requires the absent host-provided `nixos/hardware-configuration.nix` and real
  networking settings; `networking.nix` has placeholders. Preserve
  `system.stateVersion` unless explicitly migrating the host. `nixos/harness.nix`
  is separate and is not imported by the main configuration.
- Report exactly which checks ran and any environment limitations.

Card translations live in each app's `translations` language map in the config,
with English base names/descriptions as fallback. New cards/languages require no
bundled card catalog changes. Config language keys are BCP 47 tags. The bilingual
app-list revision uses `landing_apps_v14` in its declaration and service reference.

The landing app list is a Docker config sourced from `LANDING_APPS_FILE`
(default `./landing-apps.json`). The example lists Files, Notes, Chess, Sudoku, Planner, Logs and Metrics; use an empty
`apps` array for Sign in alone. See the [landing config reference](https://github.com/razzie-cloud/landing#configuration)
for fields and icon presets. Editing a Docker config requires a new config name
for an existing Swarm deployment; update both its declaration and service reference
before deploying another changed file. Landing shows Logs and Metrics
only in signed-in administrators’ Administration section;
Dozzle remains protected by gateway admin authorization.
`DOMAIN` also supplies Home as `LANDING_ORIGIN` to Files, Notes, Chess, Sudoku and Planner. Gateway
uses the public apex for `LANDING_ORIGIN` and Home for `HOME_ORIGIN`, so its logo
returns signed-out visitors to the public landing page.

Files, Notes, Chess, Sudoku and Planner use ACCESS_GATEWAY_URL=http://access-gateway:8080 for startup public-key
discovery and mandatory PASETO identity verification. Publish a supporting gateway
before enabling this stack configuration; Swarm retries startup failures. Strip
X-Auth-Request-Token before auth and copy it with UUID/name. Notes admin routes
also require signed admin=true internally, using the same role check as shared
connections and Files. Legacy proxy mode never grants admin rights. Public
share hosts strip the token and keep capability access. Key discovery uses the
private network; public app ORIGIN remains the audience. Expired verification
keys never grant access during a gateway outage.

Scoped broker deployment defaults to BROKER_AUTH_MODE=token. Read
[broker-authentication.md](docs/broker-authentication.md) before changing cmd/infra-helper/deploy.go,
policy or secret lifecycle. deploy.sh delegates to Go; make config validates
rendered references and the actual Swarm stack schema offline; deploy validates
policy with the selected broker image. Normalize Compose-only null command fields,
dependency maps, string octal mount modes, numeric CPU limits and string published
ports before Swarm validation. Swarm resource
names must fit its 64-character limit; retain existing valid names when shortening
long identities. Convergence normalizes only Docker's service/task default-field
differences while keeping application configuration and credentials exact.
Create token/probe helpers with --detach=true and use the bounded task checks;
synchronous Docker service creation can hang after a one-shot probe completes.
Verify selected images with pulls through the target daemon, which checks its
platform and registry access; local CLI manifest inspection may reject OCI indexes
or hit a separate registry rate limit.
Compose config already escapes shell dollars for its next loader. Do not escape
the rendered document a second time; test command substitution, variables, PID
expansion and literal environment dollars through the stack interpolation step.
Production uses verified TLS and per-client secrets. The broker-only legacy HTTP
listener is permitted solely during migration of an existing tokenless stack.
`make broker-pki` automates a dedicated internal CA and Swarm TLS secret for new
installations using Go 1.27, sharing the deployment lock. It preserves
existing inputs and refuses implicit key rotation or missing-secret replacement.
Keep CA keys under ignored pki/ with owner-only permissions; server keys pass
directly to Swarm stdin. Test setup with the PKI tests in cmd/infra-helper/pki_test.go and real OpenSSL.
Use the deployment tests in cmd/infra-helper/deploy_test.go with its isolated fake Docker; never validate by deploying.
Extra apps use their upstream images directly. Broker environment declarations
use container labels `io.razzie.broker.env.<VAR>: adapter/instance?client=client`;
the helper consumes them before deployment. Fetches run in a temporary manager
curl helper on internal, with existing scoped tokens, verified CA trust, bounded
responses and no redirects. Require the deployed policy to match local policy;
update policy/tokens through core deployment first. Fetch failures must leave app
service specs untouched. `config-extra` stays offline with placeholder URI values.
See docs/operations.md#extra-apps and cmd/infra-helper/extra_test.go.

One landing service uses `PAGE_MODE=both`, `ACCESS_GATEWAY_URL` and a shared
app-list Docker config to serve the public apex and authenticated `home.<DOMAIN>`
by original Host on port 8080. Caddy's two site blocks use the same upstream;
Home HTML and callbacks use ordered identity stripping, gateway forward auth
and verified header copying, with no URI rewriting. Bundled assets can use
the opt-in public asset route. Home verifies PASETO request identity and
renders a personal welcome plus gateway device/session links; health probes use
the private port.
Gateway `HOME_ORIGIN` makes Home the direct sign-in destination while pending
app SSO flows retain their return destination. Files and Notes use Home for
`LANDING_ORIGIN`; Gateway uses the public apex when signed out and HOME_ORIGIN
when signed in. The apex stays public. Publish gateway/landing images supporting
combined hostname routing and create Home DNS before rollout.
Both pages share startup/restart availability: failed startup key discovery
restarts the combined service. When upgrading from two services, explicitly
remove the obsolete `<stack>_home` service after rollout; deployment does not
prune removed services automatically.

Dev Tools joins internal/web for private Gateway discovery and bounded HTTPS DNS
egress. It uses two stateless replicas and DEVTOOLS_IMAGE_TAG, without a broker
grant or app secrets. Only its DNS API sends user input to the server. Keep
DEVTOOLS_DNS_DOH_URL operator-only and the private readiness acceptance checks.

Gomoku uses `GOMOKU_IMAGE_TAG`, `gomoku` / `shared-gomoku`, its own scoped
`postgres/gomoku` grant and two replicas capped at 1.25 CPU / 512 MiB each. Rapfi
is bundled in the app image with matching weights and corresponding source;
there is no Gomoku worker/token/callback service. Preserve Chess's public/protected
routing boundary and include Gomoku in token mounts and replica readiness.
Its new remote/image and parent gitlink publication remain pending.

Collections adds two private replicas using `COLLECTIONS_IMAGE_TAG` and the scoped
`postgres/collections` grant. The helper uses UID 10001 for its token and checks
replica readiness. Collections is an independent parent submodule; publish a
compatible image before deployment. Back up its whole
PostgreSQL database, including immutable schemas, records, views and receipts.
The Gateway allowlist now enumerates known protected origins; custom protected
apps need an explicit entry instead of relying on the previous domain wildcard.

Watchtower uses WATCHTOWER_IMAGE_TAG, two signed-in replicas and a dedicated
postgres/watchtower grant with token UID 10001. Preserve private probes,
ordinary forward auth and the exact Gateway origin. The synchronous version
has no Gateway service credential or scheduling worker.
