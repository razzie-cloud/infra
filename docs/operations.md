# Infrastructure operations

See the [README](../README.md) for prerequisites and first deployment, and
[AGENTS.md](../AGENTS.md) for deployment invariants and verification.

## Image selection and deployment

Copy `.env.example` to `.env` and set the nine platform service image tags to
published releases. The example contains third-party image tags and operator defaults;
RazChess, UUID, GeoIP and 0x40hues live in `extra/`, with fixed defaults and optional image tag overrides.
Other image tags must be supplied explicitly. Keep platform release selections
in the ignored `.env` rather than updating stack files or documentation for each release.
Set `LANDING_IMAGE_TAG` to a published `ghcr.io/razzie-cloud/landing` image built
from the independent `razzie-cloud/landing` repository. The [landing-page guide](https://github.com/razzie-cloud/landing#releases)
covers building and publishing it. Page and logo updates need a new image tag;
Swarm does not build images or read this checkout's assets from a bind mount.
In a parent Razzie Cloud checkout, `make latest-tags` discovers remote stable platform
releases and initializes or updates this file automatically. It does not query
RazChess, UUID, GeoIP or 0x40hues remotes or change their overrides.
Discovery includes `LANDING_IMAGE_TAG`, `CHESS_IMAGE_TAG` and `SUDOKU_IMAGE_TAG` from their independent
repositories. It sets `CADDY_IMAGE` from the newest infra release with a GHCR
manifest. Every platform remote needs a stable Git tag. A selection failure
preserves the current environment file.

Run from this directory:

```sh
make config   # Validate without deploying
make deploy   # Create missing secrets and deploy
```

For a brand new secure stack, `make broker-pki` first prepares a dedicated internal
CA, broker certificate and Swarm TLS secret. It requires Go 1.27 and
preserves existing inputs without rotation. An existing operator PKI remains
supported. See [broker authentication](broker-authentication.md#images-and-tls)
for paths, key custody and renewal.

The Makefile loads `.env` and exports deployment settings. Use
`make ENV_FILE=/absolute/path config` to select another file; Make command-line
assignments override the file, for example `make deploy DOCKER_CONTEXT=my-swarm`.
Use simple `KEY=value` assignments without shell quoting or secrets in this file.
With the Docker Compose plugin, configuration can also be checked without a
daemon using `docker compose --env-file .env -f docker-stack.yml config --quiet`.

`deploy.sh` defaults to Docker context `razcloud` and stack `razzie-cloud`;
override through Make or exported environment settings. It invokes the Go
helper to validate the selected policy/image/manager, prepare scoped Swarm secrets,
retain existing database passwords, and roll out in bounded stages with
`--with-registry-auth`. Use the maintained entrypoint rather than deploying the
base stack directly. See [broker authentication](broker-authentication.md) for
PKI inputs, adapter images, mode selection, migration, rotation and recovery.
The normal `make config` check works offline; deploy also validates policy with
the selected broker image. Never put secret values in .env.

The public homepage at `razzie.cloud` proxies to the landing service on port 8080
without forward authentication. Point the apex DNS record at the Caddy ingress
host; Caddy manages its HTTPS certificate. It only joins the web overlay and has
no database, secret, volume, or published port of its own.

Other routes are `auth.razzie.cloud`, `home.razzie.cloud`, `files.razzie.cloud`,
`shared-files.razzie.cloud`, `logs.razzie.cloud`, and `whoami.razzie.cloud`. Create DNS for the share
hostname before deploying a sharing-capable files image. Its public `/s/*` and
`/static/*` routes bypass forward auth; all other paths return 404. Management
on `files.razzie.cloud` remains fully protected. `SHARE_ORIGIN` must use a separate
hostname and must not be added to `FORWARD_AUTH_ORIGINS`. Share password cookies
are host-only. Set `CAST_SHARE_TTL` in `.env` or through a Make override to adjust
temporary Cast playback access (default `6h`, positive and at most `24h`). Each
Files replica caches share/storage metadata for 30 seconds. Management changes
clear the local cache immediately and notify other replicas through JetStream
using the `nats/files` broker grant. Delivery is asynchronous. If notifications
are unavailable, revocation can take up to 30 seconds on other replicas.
Set `DOMAIN` in `.env` (default `razzie.cloud`) to change the apex and every service
subdomain together. Caddy labels, `ORIGIN`, `SHARE_ORIGIN`, `RP_ID`,
`FORWARD_AUTH_ORIGINS`, and the landing page links and metadata follow it.
Use a hostname without a scheme, port, or trailing slash, and configure DNS for
the apex and all service subdomains. A Make override such as
`make config DOMAIN=example.com` takes precedence over `.env`. Existing passkeys
are bound to the previous relying-party ID; changing domains requires enrollment
for the new auth hostname.
Back up PostgreSQL: files stores
credentials and crypt passwords there; object data stays in S3.

### Incremental core deployments

`make deploy` and the parent `make deploy-latest` use the same incremental
rollout. The latter still selects releases first. The first successful run
establishes a baseline in Swarm. Later runs print the selected service names
and submit only changed or missing services. Docker decides which tasks need
replacement. Neither command prunes services or deploys extras.

Even when zero services are selected, the helper checks tagged images through
the target daemon, acquires the deployment lock, verifies reusable resources
and checks convergence across the whole core stack. Token mode also checks
readiness and scoped access using a temporary probe. Use
`make deploy DEPLOY_FULL=1` to resubmit every core service, for example to
refresh registry credentials with unchanged image tags. This does not force
task restarts. Immutable Docker configs still need new names when edited.
See [deployment lifecycle](broker-authentication.md#deployment-lifecycle)
for the baseline and retry rules.

## Static asset caching

Select a published `ghcr.io/razzie-cloud/caddy` image with `CADDY_IMAGE`.
Tags named `caddy-v*` in the infra repository publish Caddy images with the
`caddy-` prefix removed. The image supplies Caddy Docker Proxy and the
Badger-backed HTTP cache. Keep its `/data` and `/config` volumes for TLS and
configuration.

Swarm creates the node-local `caddy_cache` volume on the manager running
Caddy. Remove an old `CADDY_CACHE_DIR` setting to switch to this volume. Caddy
refills the cache after switching storage or moving to a new manager.
The default volume uses the Docker data filesystem and has no separate quota.
For a dedicated disk limit, set `CADDY_CACHE_DIR` to an absolute, writable path
on a quota-managed filesystem on each eligible manager. Allow space for Badger
compaction and the working set. Keep one Caddy writer per cache and use
stop-first replacement. Inspect `Cache-Status` on synthetic asset requests to
verify hits.

`CADDY_STATIC_CACHE_POLICY=asset_cache_disk` enables read-through caching for
eligible static requests matched by the Caddy labels. The public asset routes
also run with the cache off. Select app images that serve bundled assets
without gateway identity. During an upgrade, older tasks that still require
identity may return 401 for assets until Swarm replaces them. Cache keys include
the original host, and requests with query strings or ranges bypass the cache.

The Dozzle route keeps admin authorization on every request, including
cache hits. Its allowlist covers the verified version's hashed Vite bundles
and icons. Extra stacks cache bundled CSS, JS, images and sounds on RazChess,
the identified CSS and JS files on 0x40hues, and GeoIP's favicon. UUID returns
generated text with no separate asset bundle. The Dozzle and extra matchers
enable caching only for the reviewed image tags. Verify the asset paths,
response types, cache headers and anonymous or admin behavior before updating
these matchers for another release. Publish the custom Caddy image and deploy
the core stack before publishing asset-route labels in the extra stacks.

Set `CADDY_STATIC_CACHE_POLICY=asset_cache_off` and redeploy core to bypass
the cache during recovery. If a custom cache directory is unavailable, unset
`CADDY_CACHE_DIR` to use the default volume.
Before rolling back to an app image that requires gateway identity for static
files, remove its public asset route so those requests go through forward auth.
For a bad asset release, switch to a fresh cache directory. Stop the writer
before removing an old cache directory. The cache contains only disposable
asset responses. Preserve the TLS and configuration volumes. Browsers can
retain a cached first-party asset for up to one minute.

## Chess bot worker

Core deployment includes a private `chess-bot` service and enables bot play in
both Chess replicas. Publish a Chess release containing the bot integration:
its release workflow builds `ghcr.io/razzie-cloud/chess` and the companion
`ghcr.io/razzie-cloud/chess-bot` from `Dockerfile.bot` at the same tag.
Select that `CHESS_IMAGE_TAG` in `.env`. The existing parent `make latest-tags`
selects this shared release tag; preflight must be able to pull **both** images
before deployment creates secrets or changes services.

`make deploy` generates the missing external `chess_bot_token` secret using 32
random bytes encoded as 64 hex characters. It passes the value to Docker on stdin,
never in command arguments or rendered configuration, and preserves an existing
secret on every redeploy. An operator-provisioned secret with that name is also
reused; it must contain a random printable token of at least 32 characters.
Unlike local Compose's `CHESS_BOT_TOKEN`, the production credential is not stored
in `.env`. No manual token copying is needed. Both containers mount this secret
with UID/GID 10001 and mode 0400 and use `BOT_TOKEN_FILE` to read it. Bot-token
creation and mounting also apply in explicit broker `none` mode; the bot
credential is independent of broker credentials.

The worker supports Stockfish and Patricia in one shared FIFO. It runs one
replica, one search at a time, with hard limits of 1.25 CPU
and 512 MiB. Stop-first updates avoid overlapping worker tasks during replacement.
`CHESS_BOT_QUEUE_SIZE` (default 8, range 1–32) controls accepted jobs including the
current turn. Set it in `.env` or use a Make override. Rejected/lost jobs retry
from Chess's PostgreSQL outbox; worker replacement can safely discard its RAM
queue. The helper waits for the worker's readiness alongside the other apps.

The worker joins only `internal`, has no published port or Caddy labels, and uses
`http://chess:8082/bot/moves` for callbacks. Chess calls
`http://chess-bot:8080/jobs`; port 8082 is never routed through the browser hosts.
Do not expose either endpoint publicly. The worker needs no broker grant,
database, persistence volume or DNS record. See the Chess repository's
`docs/bots.md` for the API and match-state contract.

For the Stockfish-only upgrade, stop both old Chess replicas/dispatchers before
introducing engine selections; old code omits the persisted engine in job
requests. Upgrade the worker and both apps together. Migration 00004 preserves
existing Stockfish choices and pending jobs. After rollout and readiness checks,
explicitly remove the obsolete `<stack>_stockfish` service: deployment does not
prune it. Reuse the current `chess_bot_token` secret. These changes do not require
new database grants or volumes.

## PostgreSQL major upgrade

`make postgres-upgrade` supports the standard local-volume Alpine PostgreSQL
17 to 18 or 19 migration. It requires one PostgreSQL replica on the sole Swarm manager,
with `DOCKER_CONTEXT` reaching that manager directly. Worker nodes are allowed.
Custom commands, external WAL/tablespaces, nonlocal volumes, and other version or
distribution migrations need a manual procedure. It does not change the local
development Compose stack.

Choose a destination tag available in `postgres`. By default the migration uses
`ghcr.io/razzie-cloud/pgautoupgrade` with the same tag; `POSTGRES_UPGRADE_IMAGE` accepts a
full custom image reference, including a registry digest.
The helper checks the actual binaries: the official destination minor version
must be at least as recent as the upgrader's binary of that same major. Starting a
newer destination minor release after migration is supported. Its bundled
PostgreSQL 17 binary must also be at least as recent as the running server, so
the upgrade never reads existing data with an older source binary. Identical
tag names can contain different releases. An incompatible upgrader is rejected
before any service stops; wait for an updated image rather than downgrading
existing database files. Both upstream and Alpine package source-binary layouts
are supported, and both image references are pinned to their pulled registry digests.
Save the destination settings in your selected ignored `.env` first:

```dotenv
POSTGRES_IMAGE_TAG=19-alpine
POSTGRES_UPGRADE_IMAGE=ghcr.io/razzie-cloud/pgautoupgrade:19-alpine
POSTGRES_VOLUME_TARGET=/var/lib/postgresql
POSTGRES_BACKUP_DIR=./backups
POSTGRES_UPGRADE_TIMEOUT=1800
```

Then run from infra, or use the parent target with `INFRA_ENV_FILE`:

```sh
make postgres-upgrade
```

Do **not** run `make deploy` between selecting these settings and completing
the migration. The mount setting defaults to `/var/lib/postgresql/data` for
existing installations; after migration it must remain `/var/lib/postgresql`.
Use the same environment file and preserve these settings on later deployments.
Make command-line overrides work, but are not persisted automatically.

The target acquires the same lock as deployment/PKI, inspects the actual volume
and node, pulls and checks both destination images, and records their registry
digests. Before downtime it creates a private local backup directory and saves
`recovery.json`, including the original image, volume mount and replica counts.
The upgrade then:

1. Scales Caddy to zero and waits for its tasks to stop, then does the same for
   PostgreSQL. All public routes, including apps without databases, are offline.
   Other services and background workers stay running and may report database
   errors. Stopping PostgreSQL prevents their database writes during backup.
2. Checks for clean PostgreSQL shutdown, mounts the volume read-only, and streams
   a compressed tar archive to the machine running Make. A `.partial` suffix is
   retained until the complete archive, gzip checksum and cluster files validate.
   Ownership and permissions are retained. External-storage symlinks are refused
   because their contents would not be included in the backup.
3. Runs a temporary `pgautoupgrade` service on the volume node using the existing
   password secret and `PGAUTO_ONESHOT=yes`, without network attachments or public
   ports. Default reindexing remains enabled. It checks successful task exit and
   the new `<major>/docker/PG_VERSION` before proceeding.
4. Updates only the stopped PostgreSQL service to the selected official image
   digest and mount, starts it, and checks SQL connectivity and server major
   version. Finally it restores Caddy's original replica count and waits for
   running tasks. No full-stack deployment or application rollout is performed.

The timeout is in seconds for each phase. Downtime includes the archive download,
local verification and reindexing; allow for database size and connection speed.
The archive and recovery metadata are mode 0600 inside a mode 0700 directory under
`POSTGRES_BACKUP_DIR` (relative paths resolve from infra). The default `backups/`
is Git-ignored. These archives contain accounts, S3 credentials and crypt recovery
passwords. Store them securely and retain the source PostgreSQL image for recovery.

### Failure and recovery

Before migration may have started, failure attempts to restore the original
PostgreSQL replica count, verifies SQL readiness, then restores Caddy. A failed
or incomplete backup never starts the upgrader.
Revert the destination image/mount settings before a normal deployment if the
upgrade did not complete; otherwise deployment could start the new image against
the original data directory.

Once the upgrade helper may have started, any failure attempts to remove it and
leave PostgreSQL and Caddy at zero replicas. The image uses `pg_upgrade --link`
and deletes old cluster directories; changing the image back is not rollback.
If helper removal cannot be verified, the deployment lock is intentionally kept.
After a machine/client crash, inspect and remove the helper before releasing the
lock named in the output; inspect `docker service ls` and the task/container state
on the volume node. A lock configuration alone does not stop an existing helper.

Use `recovery.json` and the verified `postgres.tar.gz` for recovery:

1. Keep Caddy and PostgreSQL at zero replicas and ensure no upgrade helper or other
   container is using the data volume.
2. Restore the archive into a **new, empty named volume** on the original node,
   preserving numeric ownership and permissions. Do not extract over a partially
   upgraded volume. Keep that volume for diagnosis.
3. Update the stopped PostgreSQL service to `original_image` and replace its data
   mount with the restored volume at `original_mount`. Keep the existing password
   secret. Restore its recorded replica count and verify SQL connectivity.
4. Restore the recorded Caddy replica count. Revert the image and mount settings
   in `.env` before any normal deployment. If using a new volume, also update the
   stack's volume reference to that restored volume before deploying again.

The cold archive restores PostgreSQL only. App workers remain running, so S3 and
Valkey are not part of a coordinated snapshot. After a successful upgrade, users
and workers can write new data; reverting to the archive loses those later
PostgreSQL changes unless they are reconciled separately.

### Real upgrade integration test

Run `bash scripts/test-postgres-upgrade.sh` from infra to exercise the real Make
target in a disposable nested Swarm. It requires a local default Docker daemon
with privileged-container support, Go, Make and Bash. It initializes a fresh
PostgreSQL 17 fixture with 1,000 accounts and 10,000 events, checks data/schema/role
fingerprints after migration, tests constraints and password login, then restores
the downloaded archive into a separate PostgreSQL 17 volume and compares it too.
The parent daemon's Swarm settings and existing services are unchanged; the
nested daemon and its volumes are removed on exit. Private evidence stays in the
printed temporary directory. Fixture-only upgrader logs are captured for diagnosis.
The nested daemon has no external network interfaces. Registry pulls use the
local outer daemon, and real images, including their IDs and digests, are
transferred into the fixture. Test services share only the nested daemon's
private network namespace; no Docker responses are mocked. This also works
when the machine's kernel cannot create Docker bridge veth interfaces.

The default fixture uses PostgreSQL 17.12 and upgrades to PostgreSQL 19 with the
default GHCR image. The database is created fresh, never downgraded.
`PGE2E_SOURCE_TAG` and `PGE2E_TARGET_TAG` select
other published fixture images; `PGE2E_UPGRADE_IMAGE` selects the migration image.
To test the custom PostgreSQL 17.12 to 19 upgrade:

```sh
PGE2E_SOURCE_TAG=17.12-alpine PGE2E_TARGET_TAG=19-alpine \
PGE2E_UPGRADE_IMAGE=ghcr.io/razzie-cloud/pgautoupgrade:19-alpine \
bash scripts/test-postgres-upgrade.sh
```

For a known incompatible image pair, setting
`PGE2E_EXPECT_PREFLIGHT_FAILURE=yes` instead verifies refusal with both services
still running and all original data unchanged. This test is opt-in and pulls
images; it is separate from the ordinary fake-Docker Go suite.

## Extra apps

`make config-extra` validates all `extra/*.yml` and `extra/*.yaml` files without
contacting the daemon or broker. `make deploy-extra` discovers the same files,
pulls their images, obtains database credentials, and deploys only those services.
Both targets also work from the parent checkout with `INFRA_ENV_FILE`; infra uses
`ENV_FILE`. Domain, image and Docker context overrides work as for core deployment.

Run `make deploy` first to create the internal-only `<STACK_NAME>_extra-web`
overlay and attach Caddy to both ingress networks. Allow for a brief interruption
while Caddy restarts. Once Caddy is ready, run `make deploy-extra` to move all
four services off `<STACK_NAME>_web`. Schedule this when RazChess has no active
games because replacing its task clears in-memory sessions.

Extras can reach one another and Caddy on `extra-web`. Hues has no other
network or direct internet egress. UUID alone joins the `uuid-egress` overlay
created by `make deploy-extra`. GeoIP and RazChess also retain
`<STACK_NAME>_internal` for their Valkey connections. Only the temporary helper
needs to contact the broker on their behalf.

Core and extra deployments share the deployment lock, never prune,
and leave each other's service specs unchanged. Removed YAML files do not remove
running services; remove obsolete services explicitly after reviewing them.

Declare broker bindings as service container labels (not `deploy.labels`):

```yaml
services:
  example:
    image: your-published-image
    labels:
      io.razzie.broker.env.REDIS_URI: valkey/example?client=example
      io.razzie.broker.env.DATABASE_URL: postgres/example?client=example
    networks: [internal, extra-web]
networks:
  internal:
    external: true
    name: ${STACK_NAME:-razzie-cloud}_internal
  extra-web:
    external: true
    name: ${STACK_NAME:-razzie-cloud}_extra-web
```

Each label maps an environment variable to `adapter/instance?client=client_id`.
Supported adapters are `postgres`, `valkey`, `redis` and `dragonfly`; Redis aliases
Dragonfly, while this installation uses Valkey. Use lowercase letters, digits
and underscores for instance names (up to 128 characters). Do not also define the
target variable in `environment`. Other environment variables and app arguments
are preserved. Apps needing a CLI flag can use a quoted shell entrypoint referring
to `$$REDIS_URI`, as GeoIP does. Compose interpolation requires `$$`.

In token mode add matching exact grants for each client in `broker-clients.yml`,
then run `make deploy` to publish policy and prepare tokens before `make deploy-extra`.
Extra deployment requires the selected policy to match the deployed policy and
reuses existing token secrets; it never generates master keys or rotates tokens.
Disabled, missing or unauthorized clients stop extra deployment. Explicit
`BROKER_AUTH_MODE=none` uses the existing private HTTP broker without token/CA
resources and refuses an already enforcing broker.

Set `BROKER_FETCH_IMAGE` from `.env.example` to a published curl 8.3+ image with
`/bin/sleep`. A temporary manager helper mounts only the needed scoped tokens and
public CA, joins the private internal overlay and fetches bounded URI responses
with verified TLS and no redirects. All lookups must succeed before apps update.
Logging is disabled and helper cleanup runs on failure/interruption. Responses
are validated and injected into service environments, so Docker administrators
can inspect database credentials. They are not printed or saved in `.env`.
Restarted tasks keep their injected URIs; use `make deploy-extra` to refresh them.
This target provisions instances but never deletes databases or copies old data.
Revoking a broker token does not revoke database credentials already issued.

## Sudoku release

Publish the independent Sudoku repository and image before selecting
`SUDOKU_IMAGE_TAG` or registering its parent submodule pin. The default app
list requires a published Landing image containing the `sudoku` icon. Point
`sudoku.<DOMAIN>` at Caddy. The Gateway's existing wildcard covers the host,
and Caddy sends management paths through ordinary `/forward_auth`.

Sudoku runs two replicas sharing PostgreSQL. The dedicated `sudoku` broker
client can provision only `postgres/sudoku`. Back up that database to preserve
random games, archive entries and personal puzzle attempts and completions.

## Chess cutover and rollback

Chess is a core first-party service at `chess.<DOMAIN>`. Its match, puzzle and
management routes require ordinary `/forward_auth` and signed Gateway assertions. Its separate public
host `shared-chess.<DOMAIN>` admits only `/g`, `/guest-sessions`, `/play/*`,
`/watch/*` and `/static/*`; identity headers are stripped and all other paths
return 404. The existing gateway wildcard includes these subdomains, but the
public proxy and app routers expose no authenticated callback/management routes
there; keep that boundary when adding paths. Guest playing fragments are exchanged only after an
explicit button press. Viewing tokens are separate, read-only capabilities.
Never enable proxy access logging that records `/watch/*` capability URLs.

Publish the independent Chess repository/commit and image before selecting
`CHESS_IMAGE_TAG`. Parent registration is pending while its remote is unavailable;
never publish a parent pin referencing an unavailable commit. Prepare DNS/TLS for
`shared-chess.<DOMAIN>`. The landing app list uses the `chess` knight icon and Docker config `landing_apps_v7`;
publish a Landing image with that icon before selecting it for rollout.
Validate the core and extra stack/helper checks before any separately authorized
rollout. Source changes and successful config validation do not deploy anything.

Public RazChess remains hosted by `extra/razchess.yml` at `razchess.<DOMAIN>`,
without gateway authentication. It keeps the `<STACK_NAME>_razchess` service name,
its existing `razchess` broker grant and Valkey data, and one replica because
active game sessions are held in memory. `RAZCHESS_IMAGE_TAG` optionally overrides
its image tag independently of core Chess.

An older running RazChess service may still advertise `chess.<DOMAIN>`. At
authorized cutover, record/back up its service spec and Valkey data, point
`razchess.<DOMAIN>` DNS at the Caddy ingress host, and run `make deploy-extra`
to move its route before deploying core Chess. Do not let both services advertise
`chess.<DOMAIN>`. Keep the RazChess service, grant and data for continued hosting.

Back up the complete new Chess PostgreSQL database: active and archived matches,
moves, capabilities/sessions, creation tombstones, puzzle editions/definitions,
attempts and `BIT(256)` completion records are durable. The service does not
expire idle matches. PostgreSQL is the only required Chess backend; the separate
`chess` broker client has only the `postgres/chess` grant. Keep puzzle sources and
compiled seed artifacts with the service release. Published slots cannot be
reassigned; a changed puzzle definition requires a new collection edition.

Legacy room IDs, unrestricted move permissions and Redis games are not imported
automatically. Preserving those rooms needs an explicit offline importer and an
ownership/guest-seat assignment procedure before cutover. Never assign rooms to
cloud users implicitly. New Chess matches/progress do not synchronize back.

Rollback can restore the preserved legacy route after removing the new Chess
hostname advertisement, while keeping all new Chess PostgreSQL data intact.
Use only one hostname owner at a time. Restoring an old binary is not a schema
rollback; schema downgrades require a separate tested procedure.

## UUID and GeoIP

UUID and GeoIP retain public `uuid.<DOMAIN>` and `geoip.<DOMAIN>` hostnames,
without gateway authentication. Only Caddy publishes ingress ports. Their images
come from `ghcr.io/razzie`; optionally override `UUID_SERVER_IMAGE_TAG` and
`GEOIP_SERVER_IMAGE_TAG` in `.env`. Verify published image tags before deploying.
GeoIP joins both overlays and receives its own broker-managed Valkey URI at
deployment; its entrypoint translates `REDIS_URI` into the upstream `--redis`
flag. UUID needs no database. It receives requests on `extra-web` and uses
`uuid-egress` for outbound DNS and HTTPS to www.random.org. This overlay allows
general outbound access. Without a seed, the task can appear healthy while
requests hang. Verify that `https://uuid.<DOMAIN>/` returns a UUID within a few
seconds and check the service logs for recurring seeder errors.

Caddy publishes ports 80/443 in host mode so GeoIP receives the visitor's public
IP in `X-Forwarded-For`. Point public DNS at the manager running Caddy; host-mode
ports are available only on that node. Keep one Caddy task per ingress host.
Preserve the existing Caddy data volume through DNS/TLS changes and allow
certificate issuance retries to complete.

## 0x40hues

0x40hues retains the public `hues.razzie.cloud` hostname, proxying to port 8080
without gateway authentication. It joins only `extra-web` and needs no database,
secret, or persistent volume. Its image comes from `ghcr.io/razzie/0x40hues`;
`HUES_IMAGE_TAG` optionally overrides the fixed extra YAML default. `make latest-tags`
does not query its remote or change the override.

## Switching from Dragonfly to Valkey

Select `VALKEY_IMAGE_TAG` from `.env.example` (9.1.0+ is required) and remove the
obsolete `DRAGONFLY_IMAGE_TAG` setting. Publish a broker image with Valkey support
and automatic `ACL SAVE` for configured ACL files, then select its tag in `.env`.
Validate with `make config` before an explicitly authorized deployment.

Deployment creates a separate `valkey_password` secret and `valkey_data` volume;
it keeps the old Dragonfly secret and volume. The gateway now discovers its URI
through `/v1/instances/valkey/access_gateway/uri`, while the broker uses database 0
for metadata and allocates from the other 15 databases. Increase `--databases` at
server startup if needed. Keep Valkey standalone and dedicated to this broker.

Valkey persists data with AOF and an every-second fsync, with ACLs stored
separately in `/data/users.acl`. Back up both together. The initial admin password
is hashed from `valkey_password` only when the ACL file is first created; changing
the secret alone does not rotate an existing volume's password.

Existing sessions are not migrated: users sign in again with their existing
PostgreSQL-backed accounts and passkeys. Restart both gateway replicas during the
switch so they fetch Valkey credentials. `stack deploy` does not prune the old
Dragonfly service; after verifying the new stack, remove that service explicitly.
Retain its secret and data until rollback is no longer needed. Do not restore
Dragonfly snapshots into the new Valkey volume.

## NATS JetStream

Select the Alpine `NATS_IMAGE_TAG` from `.env.example` and publish/select a
database-broker image with NATS identity generation. On first deployment,
`make deploy` uses the selected broker image to generate files in
`NATS_IDENTITY_DIR` (default `./.local/nats`). Later deployments reuse those
files. If the files are missing and Swarm already has NATS state, restore the
original files before deploying. Swarm mounts `nats.conf` as a config and
`broker.json` as a secret only in the broker. Preserve both with backups of the `nats_data`
volume, which holds the account resolver and JetStream data. Keep the single
NATS task on the manager with that volume. The client port stays on the internal
overlay and the monitor is available inside the NATS container.

Give each consumer an exact `nats` grant in the broker policy and fetch
`/v1/instances/nats/<name>` for the endpoint and standard NATS credentials.
See the [broker's JetStream reference](https://github.com/razzie-cloud/database-broker/blob/master/docs/reference.md#nats-jetstream).

## Replicas

Gateway and broker run two replicas each. Use published images
with coordinated startup and provisioning. Replicas can start together and share
backend state without sticky sessions or extra application volumes. Keep the same
image, environment, and backend connections on both replicas. Gateway rate limits
apply separately to each replica.

When upgrading from older images, pause new-instance provisioning and avoid
overlapping old and new initialization until all replicas support coordination.
Schema changes must remain compatible with any code still running. Keep the
broker's Valkey credential reservations and database ownership registry alongside
its published metadata and ACL file;
see the [broker reference](https://github.com/razzie-cloud/database-broker/blob/master/docs/reference.md#multiple-replicas)
for coordination and recovery details.

Both replicas may run on the same node. For host redundancy, check their placement
and allow capacity for both processes and their connection pools. PostgreSQL,
Valkey, NATS, and Caddy remain single instances, so backend or host failures can still
interrupt service. Valkey persists data with AOF and an every-second fsync, and
keeps ACLs in `/data/users.acl` on `valkey_data`. The broker saves that ACL file
before publishing credentials; back it up with the data. Initial admin credentials
are hashed from `valkey_password` only when the ACL file is first created. Changing
the secret alone does not rotate an existing volume's admin password.

## Caddy usage metrics

Grafana is available at `https://metrics.<DOMAIN>`; prepare its DNS record before
rollout. Signed-in administrators can also open Metrics from Home’s Administration
section. Publish the Landing image with Metrics visibility support and select it
before rolling out the updated `landing_apps_v11` app-list config. Select
`PROMETHEUS_IMAGE_TAG` and `GRAFANA_IMAGE_TAG` from `.env.example` in the operator
environment. Parent `make latest-tags` fills these selections when missing and
preserves existing overrides. The collectors use upstream images; no gateway
release is required when `/forward_auth/admin` is already available.

Every Grafana path, including `/_auth/callback`, assets, APIs and live connections,
uses `/forward_auth/admin`. Anonymous requests follow gateway sign-in; regular
users receive 403. Caddy strips supplied identity and auth-proxy headers before
copying the verified UUID/name. Grafana uses header authentication with a Viewer
role, disables local/anonymous login and bootstrap admin creation, and does not
issue an independent login token. There is no additional password to initialize.
Use Gateway to sign out and manage administrator access.

The Prometheus data source and English/Hungarian Caddy dashboards are provisioned
on first launch. Grafana opens the English dashboard; its English / Magyar links
switch dashboard language while retaining the host selection and time range.
The host selector supports one, multiple or all hosts. Panels show request totals,
HTTP response body traffic, server error percentage, active requests, request
rate, p95 latency, status codes and response bandwidth. Counts include bots,
authentication and static assets, rather than distinct visitors. `handler="subroute"`
selects Caddy's site routes once, avoiding middleware double counting and excluding
the scraper endpoint and automatic HTTP-to-HTTPS redirects. Range totals are
Prometheus counter estimates; response bytes are not network billing totals.

Caddy's `caddy_0.metrics.per_host` deployment label creates global metrics options
separately from `(access_gateway)`. `caddy_1` serves `/metrics` on private port 9180;
no host port is published. The admin API remains on container loopback. Prometheus
scrapes `caddy-metrics:9180` every 30 seconds on the private `monitoring` network.
Only Caddy, Prometheus and Grafana join that network. Prometheus has no public
route, host port, Docker socket or backend database access.

Prometheus retains up to 15 days of history with a 2 GB TSDB retention threshold.
This threshold is not a filesystem quota: WAL, head data and delayed compaction
need extra disk headroom. It has a 512 MiB / 0.5 CPU limit; Grafana has a
512 MiB / 0.5 CPU limit. These are limits, not expected idle consumption; inspect
`docker stats` after representative traffic and dashboard queries before reducing
them. Per-host histograms increase series count as hosts/methods/statuses grow.

`prometheus_data` and `grafana_data` are ordinary stack volumes: Docker creates
`<stack>_prometheus_data` and `<stack>_grafana_data` on first deployment, with image
permissions, without remote `mkdir`, bind mounts or `docker volume create`.
Both services run one task on a manager and use stop-first updates. The volumes
are node-local, following the database's placement pattern: preserve the same
manager placement when operating a multi-manager Swarm, and back up/restore the
volumes before moving tasks. Recreating tasks on that node retains history and
Grafana preferences; deleting volumes loses them.

Settings, the data source and dashboards ship as versioned Docker configs from
`monitoring/`. They require no files on the remote host. When changing a deployed
config's contents, increment its `_v1` name in both declaration and service mount
before rollout; Docker configs are immutable. Provisioned dashboards are read-only.

## Dozzle

Dozzle is available at `https://logs.razzie.cloud`; create its DNS record before
deployment. In the parent checkout, `make latest-tags` adds the default
`DOZZLE_IMAGE_TAG` from `.env.example` to an existing `.env` when it is missing.
Use a gateway image with `/forward_auth/admin` support. Every Dozzle path,
including `/_auth/callback` and streaming APIs, uses that endpoint: signed-in
regular users receive 403, and the current admin role is checked on every request.
Its origin is included in `FORWARD_AUTH_ORIGINS`. Dozzle's HTTP port stays private;
only Caddy publishes ingress ports.

The [forward-proxy provider](https://dozzle.dev/guide/authentication/forward-proxy)
accepts configurable identity headers. We map `DOZZLE_AUTH_HEADER_USER` to
`X-Auth-Request-User` (account UUID) and `DOZZLE_AUTH_HEADER_NAME` to
`X-Auth-Request-Name` (username), using the gateway's existing response headers.
Email is optional and is not supplied. Caddy strips client-supplied identity and
`Remote-*` headers, including Dozzle's default email, filter, and roles headers,
before copying verified identity. Gateway authorization controls who may enter;
Dozzle container actions and shell access are disabled.

Dozzle uses [Swarm mode](https://dozzle.dev/guide/swarm-mode) with a global service
to collect logs from every node and discover peers over the web overlay. Each
node mounts its local Docker socket and has its own `dozzle_data` volume for
settings; settings are not shared between nodes. The read-only socket mount does
not restrict Docker API operations. Dozzle and the overlay must remain trusted;
do not publish its port or expose the Docker socket.

Card translations live in each app's `translations` language map in the config,
with English base names/descriptions as fallback. New cards/languages require no
bundled card catalog changes. Config language keys are BCP 47 tags. The bilingual
app-list revision uses `landing_apps_v11` in its declaration and service reference.

The landing app list is a Docker config sourced from `LANDING_APPS_FILE`
(default `./landing-apps.json`). The example lists Files, Notes, Chess, Sudoku, Logs and Metrics; use an empty
`apps` array for Sign in alone. See the [landing config reference](https://github.com/razzie-cloud/landing#configuration)
for fields and icon presets. Editing a Docker config requires a new config name
for an existing Swarm deployment; update both its declaration and service reference
before deploying another changed file. Landing shows Logs and Metrics
only in signed-in administrators’ Administration section;
Dozzle remains protected by gateway admin authorization.
`DOMAIN` also supplies Home as `LANDING_ORIGIN` to Files, Notes, Chess and Sudoku. Gateway
uses the public apex for `LANDING_ORIGIN` and Home for `HOME_ORIGIN`, so its logo
returns signed-out visitors to the public landing page.

## Signed identity between services

Files, Notes, Chess and Sudoku in this stack set `ACCESS_GATEWAY_URL=http://access-gateway:8080`.
They fetch `/.well-known/paseto-keys` at startup and refresh expired public-key
sets on use. Caddy strips incoming `X-Auth-Request-Token` and copies the gateway's
PASETO beside UUID/name. Assertions bind the app origin, method, URI and identity;
both apps authorize their admin actions internally from signed `admin=true`.
Every Files/Notes management path uses ordinary `/forward_auth`; Notes maintenance APIs need
no proxy role marker. Legacy proxy mode never grants admin rights. Publish and
select a Notes image using this signed-role check before applying the simplified
proxy rules; older images still require the removed marker and will deny admin APIs.
Public shares and private health probes keep their existing access rules.
Keys rotate daily in shared Redis/Valkey with overlapping public keys.
Discovery outages cannot extend trust
past cached expiry. Upgrade/publish the gateway before enabling verification in
Files/Notes; select published images before rollout. See the gateway's
[signed identity contract](https://github.com/razzie-cloud/access-gateway/blob/master/docs/reference.md#signed-proxy-identity).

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

## Planner release

Publish the Planner and infra commits, then a tagged `ghcr.io/razzie-cloud/planner`
image before publishing the parent pins or selecting `PLANNER_IMAGE_TAG`. Prepare
DNS/TLS for `planner.<DOMAIN>`. Core deployment provisions the scoped `planner`
broker token and PostgreSQL instance; both replicas share the database without
sticky routing. Back up that whole database. No application S3/Valkey backend or
new operator-managed planner secret is needed. The landing app-list update uses
`landing_apps_v7`; keep its declaration and service reference together. Do not
apply validation placeholder tags to a live stack.


### Notes public shares

Notes also serves `shared-notes.<DOMAIN>` with `SHARE_ORIGIN` on that host.
Prepare its DNS/TLS before rollout and publish a Notes image with sharing support
before applying these labels. The public host strips incoming gateway identity,
proxies only `/s/*` and GET/HEAD `/static/*`, and rejects all management paths.
It stays outside `FORWARD_AUTH_ORIGINS`; preserve Host to the app.

Migration 00013 adds durable shares without changing S3 objects. Back up these
records with Notes settings and secrets, including password hashes and per-share
session keys. Both replicas consult PostgreSQL for each public request; there is
no authorization cache, NATS account, affinity or new Docker secret. Revocation
applies to the next request after commit; in-flight downloads can finish. Password
cookies survive restarts/replica changes and never bypass share expiration.
Shares cannot grant edits; notebook and diagram-book scopes remain separate even
when their physical S3 roots coincide. See Notes' architecture reference for
attachment, raw-Markdown and live/path-bound behavior. Source/config changes do
not publish an image or deploy the service.

## Dev Tools release

Publish Dev Tools component commits and a tagged `ghcr.io/razzie-cloud/devtools`
image before selecting `DEVTOOLS_IMAGE_TAG`. Prepare DNS/TLS for
`devtools.<DOMAIN>`. Two replicas use Gateway identity without a database,
broker token, secrets or affinity. The helper probes each replica's readiness.
Only DNS inputs leave the browser; `DEVTOOLS_DNS_DOH_URL` selects an
operator-managed HTTPS endpoint compatible with Cloudflare's JSON DoH API.
Resolver failure affects the DNS tool, not readiness. The app list uses the new
`landing_apps_v8` config name; update both references when changing it again.
Source/config validation is not authorization to deploy.

## Gomoku release

Gomoku source integration adds `gomoku` / `shared-gomoku` hostnames, a dedicated
`postgres/gomoku` scoped broker grant and the appended translated landing card.
Publish the independent component repository, component commit and GHCR image
before publishing its parent gitlink. Select a published `GOMOKU_IMAGE_TAG` and
an updated `LANDING_IMAGE_TAG`; leave existing operator selections untouched.
Prepare both hostnames' DNS/TLS before separately authorized deployment. See the
[component release handoff](../../gomoku/docs/release.md).

The app has two replicas, each limited to 1.25 CPU / 512 MiB. Rapfi and its pinned
weights/source are inside the app image, with one search per replica; there is no
new worker, bot token, Valkey instance or callback port. The helper supplies the
existing scoped broker-token/CA pattern and probes both app replicas. Back up the
full Gomoku PostgreSQL database, including capabilities and puzzle completions.

## Manual Watchtower ingestion

This opt-in channel connects signed manual Watchtower runs to owner-approved
Collections targets. Publish both compatible images/migrations before enabling.
All four integration settings default to empty in `.env.example` and are exported
through Make. Set both Collections settings, then both Watchtower settings:

```dotenv
COLLECTIONS_INGEST_PORT=8082
COLLECTIONS_INGEST_CLIENTS={"watchtower":"https://watchtower.razzie.cloud"}
WATCHTOWER_COLLECTIONS_ORIGIN=https://collections.razzie.cloud
WATCHTOWER_COLLECTIONS_INGEST_ORIGIN=http://collections:8082
```

For a custom DOMAIN, explicitly replace **both public integration origins** with
`https://watchtower.<DOMAIN>` and `https://collections.<DOMAIN>`; keep the private
service destination unchanged. JSON must remain one exact object; do not add shell
quotes to Make's dotenv assignment. A partial pair, duplicate JSON key/origin,
unsupported client, invalid origin or colliding port fails startup without printing
values. `{}` with the listener enabled denies all producers. Verify identical
registries across replicas before opening pairing. The fixed callback remains on
Watchtower's existing authenticated public hostname.

The separate listener has no host port, Caddy route, public probes, CORS, cookies,
redirects or forwarded identity. Keep labels and healthchecks targeting 8080.
Do not add another Gateway origin, shared database, broker grant or startup
ordering dependency. A wildcard listener is reachable from any attached network;
Docker membership alone authenticates nothing. Browser owner management and
revocation remain available on Collections' normal port when ingestion is disabled.

**Accepted transport limitation:** private HTTP exposes codes and durable bearer
secrets to observers of the hosts, discovery, proxy or network path. A copied secret
can append until revoked; an active intermediary can alter measurements or replies.
Deduplication only protects retries. Enable only on a trusted network path. This
custom flow borrows S256, does not claim OAuth compliance, and can upgrade to verified
private server TLS without changing consent or mapping semantics. Credentials and
selected values never belong in access/debug logs, tracing or metrics. Protect both
full databases/backups as secrets.

Roll out compatible disabled binaries/migrations first. Enable Collections before
Watchtower; disable Watchtower sending before disabling the listener. Outage leaves
local revocation pending: revoke through Collections while Watchtower is offline,
and check the Connections list before explicitly removing a local secret after a
401. Revocation serializes with append and preserves stored rows. Account disablement
blocks new signed manual work but does not independently revoke a bearer grant.
Manual grant revocation is required for immediate receiver-side disablement.

After restore leave ingestion off. Invalidate restored Collections grants and pending
approvals, discard Watchtower's stale pairing/connection credentials and queued
payloads, then reconnect before resuming. Never roll back by dropping records or
schemas. On credential compromise revoke the affected grant and reconnect. Scheduling,
workers, autonomous retries and independent account eligibility remain a separate
reviewed release. Run `python3 ../scripts/test-ingestion-config.py` and the offline
infra helper tests for configuration checks; no validation command should deploy.

## Watchtower scheduling

The core stack defaults to manual checks. Review the Gateway eligibility
contract and revocation window before enabling background checks. Watchtower
uses a private overlay shared with Gateway, and Gateway binds the eligibility
listener only to its address on that network. Set
`WATCHTOWER_ELIGIBILITY_SUBNET` to an unused private subnet if the example
overlaps a Swarm or host network.

When private eligibility is enabled, `make deploy` creates or reuses the
Docker secret named by `WATCHTOWER_ELIGIBILITY_TOKEN_SECRET`. Both services
mount the same token. Watchtower sends it over HTTP on the private overlay
to Gateway's listener on port 8081. Keep that network limited to the two
services and run it only on trusted Swarm hosts. Plain HTTP relies on the
private network to prevent others from reading the token or altering
eligibility responses. To rotate the token, change the secret name and roll
both services with scheduling disabled, then enable scheduling again.

Set `WATCHTOWER_ELIGIBILITY_ENABLED=true` and leave
`WATCHTOWER_SCHEDULING_ENABLED=false` while rolling out private Gateway support
and upgrading every Watchtower replica. Check that the ordinary public Gateway
route has no eligibility handler and the private listener authenticates only
requests using the shared service token. Run `make config` with the selected environment to check
stack rendering. Enable scheduling only after the replicas agree on the new
quota implementation. Review the aggregate `source.check_totals` logs for
starts, denials, quota delays, missed intervals and due lag.

To stop scheduling, set `WATCHTOWER_SCHEDULING_ENABLED=false` and roll
Watchtower with the private Gateway support left enabled. Each stopping
replica cancels its scheduled observations. Rolling replacement leaves other
replicas active until they stop. To immediately deny eligibility across
Watchtower replicas, take the dedicated Gateway listener out of service.
Manual checks continue under the shared quotas and saved schedules are kept.

## Watchtower Telegram

Keep `WATCHTOWER_TELEGRAM_ENABLED=false` for the first rollout. Enable
`WATCHTOWER_ELIGIBILITY_ENABLED=true` to prepare private eligibility and the
separate `watchtower_telegram_key` Swarm secret. The helper creates this key
once as 32 random bytes encoded in hex. Only Watchtower mounts it. Preserve
it across releases and protect Swarm backups separately from PostgreSQL.
Scheduling can stay off. Check migration 8, the key mount and authenticated
private eligibility from both replicas before enabling Telegram. Allow outbound
HTTPS to api.telegram.org. No inbound route is needed.

After enabling both replicas, use the **Bot settings** tab to register a
dedicated bot. Verify connection, a test message and /stop with a staging
account before enrolling users. Never print tokens or log outbound request
URLs. Disable Telegram on all replicas before rollback, restore or changing
the encryption key. To reset after restore, with workers stopped, clear
`telegram_jobs`, `telegram_pending`, `telegram_links` and `telegram_status`
in one transaction. Link deletion removes monitor consent. Clear the stored
bot token, ID and username and increment the configuration revision before
starting workers if the old key is unavailable. Reverify the bot, then ask
users to reconnect and opt in again. Removing local data cannot recall
Telegram messages.
