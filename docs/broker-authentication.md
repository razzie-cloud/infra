# Scoped broker deployment

Use `make deploy` from infra (or the parent). The maintained helper renders the
appropriate stack; do not deploy docker-stack.yml directly. `BROKER_AUTH_MODE`
defaults explicitly to token. Secure deployments require supporting published
broker, gateway, Files, Notes, Chess and Sudoku images, the non-secret broker-clients.yml, and
operator PKI inputs. Docker control-plane administrators remain trusted.

## Images and TLS

The broker image contains /database-broker, /broker-token and /broker-start.
Core services use scoped discovery at startup. Extra apps use their original
upstream images and receive database URIs as environment variables during
`make deploy-extra`; no adapter images or `build-broker-apps` step are needed.
See [extra apps](operations.md#extra-apps) for declarations and deployment order.
The temporary fetcher uses `BROKER_FETCH_IMAGE` (curl 8.3+ with `/bin/sleep`),
verified TLS and existing per-client Swarm token secrets. It joins only the
internal overlay, runs on the selected manager with logging disabled, and is
removed before app rollout. Fetch failure stops deployment before any app update.
The broker authenticates `client` and `token` query parameters. The fetcher uses
[curl variable expansion](https://curl.se/docs/manpage.html#--variable) to read
the mounted token, trim it and URL-encode it inside the container; Docker exec
arguments contain only the file path and URL template, never the token value.
Only database URIs enter application environments and the private temporary stack
file; broker tokens never do. Docker administrators can inspect these URIs.

Deployment verifies selected images can be pulled by the target daemon before
modifying services. Parent pins and Git tags alone do not publish images.

For a brand new installation, `make broker-pki` automates a dedicated internal CA,
broker certificate and Swarm TLS key secret using Go 1.27. Run it
before deployment (`make broker-pki deploy` runs both in order). It honors the
selected Docker context, deployment identity, BROKER_ORIGIN, BROKER_CA_FILE,
BROKER_TLS_CERT_FILE and BROKER_TLS_KEY_SECRET. The CA private key defaults to
`broker-ca-key.pem` beside the CA certificate; BROKER_CA_KEY_FILE overrides it.
The ignored `pki/` directory is created with owner-only access and the CA key
with mode 0600. Back up that key securely for renewal. The server private key
passes from process memory directly to Swarm secret stdin and is not saved locally.
The CA lasts ten years and the broker certificate lasts 397 days; renewal remains
an explicit operation. Repeating setup validates and reuses existing public inputs
and the secret, without rotating keys. Missing public inputs for an existing secret,
or a missing secret for an existing certificate, stop setup rather than replacing
credentials. Setup shares the deployment lock and can resume interrupted public
certificate publication after successful secret creation.

Alternatively, provision a certificate with `database-broker` in its SANs, its
issuing CA and a private key using an existing operator PKI. Set BROKER_CA_FILE,
BROKER_TLS_CERT_FILE and BROKER_TLS_KEY_SECRET. Create the TLS key as an
operator-managed Swarm secret, never in Git or .env; deployment verifies its
existence and mounts it only into the broker. Certificate/CA configs are
content-addressed. Renewal uses new public
certificate bytes and a new secret name when the private key changes. It is
independent of the token master key. No certificate verification is disabled.

BROKER_ORIGIN defaults to https://database-broker:8443. The broker remains private
on the internal overlay. The cached health endpoint has a separate loopback-only
HTTP listener at 8081 inside the broker container. There is no provisioning route
on that listener. Consumer CA trust is mounted explicitly, including into the
extra deployment fetcher. Production token mode refuses a plaintext broker origin.
Isolated local Compose intentionally uses HTTP and independent development keys.

## Deployment lifecycle

The helper needs Go 1.27 (standard library only), Bash, Make, Docker Compose and
a Docker CLI providing `docker stack config`. DOCKER_CLI can select a compatible
client by absolute path without changing the system installation or active context.
Every Docker command targets DOCKER_CONTEXT; no global context changes occur.
`make config` validates interpolation, final references and the Swarm stack schema offline with
placeholder auth resource names. Deployment additionally validates policy with
/broker-token from the selected image, verifies the target is an active manager,
checks PKI certificate validity/hostname/chain with the same image and validates
the final stack before rollout. Compose pulls through the target daemon with
up to four concurrent pulls and a five-minute deadline for the batch. Tagged
images are checked on each run because a tag can move. Digest-pinned images
can reuse the daemon cache. If the daemon lists multiple digests for a tag,
the helper checks the digest reported by a direct pull of that tag. If the
digest remains ambiguous, Swarm resolves the image during rollout. The helper
rechecks the deployed mode under the lock to prevent a stale downgrade.

An atomically created stack-scoped Swarm config serializes deployment across
operator hosts. A concurrent deploy fails safely. A hard-killed deployment can
leave its lock: inspect that lock's ownership/run label and confirm no deployment
is active before explicitly removing it. Helpers terminate after at most 15
minutes. Ordinary failure, SIGINT, SIGHUP and SIGTERM remove only this run's helper
and lock; helper cleanup also waits for manager containers to stop. Readiness and
rollout waits are bounded by DEPLOY_TIMEOUT (5–900 seconds, default 300).
Convergence prints pending service names and ready-task counts when they change,
and includes the last pending services in a timeout error. It ignores differences
in registry-derived Placement.Platforms metadata: Swarm can retain a running task
when only this scheduling metadata changes. A task with no restart policy matches
the default service policy (any exit, five-second delay, unlimited attempts).
Explicit restart changes still count. Image digests, container settings,
secret/config references and explicit placement constraints still need to match.

The helper compares each rendered service and its referenced configs, secrets,
volumes and networks with the last successful deployment. It also checks the
live service ID and Swarm Spec for changes made outside the helper. It submits
selected services through `docker stack deploy --with-registry-auth` without
pruning. Swarm manages rolling updates. A change to the broker or a missing
backend triggers a readiness check before consumer rollout. A tokenless
migration always follows the full cutover sequence below.

The stack and deployment identity scope a dedicated Swarm config with the
`core-baseline` kind. Its payload contains service names and hashes only.
After convergence and acceptance, the helper replaces this config by ID
under the lock if the hashes changed. Failed verification leaves the previous
baseline intact. If the baseline is absent, including after an interruption
during replacement, the next run submits the full core stack. Conflicting
ownership stops deployment. No application mounts this config.

A fresh key is generated from 32 random bytes, passed directly to secret creation
stdin, and never written locally, logged or exported. The versioned master secret
is mounted only into the broker and a temporary token generator. A persistent
identity config records its Swarm ID. Missing/replaced masters stop deployment;
recovery requires a new key_id. Existing database-password secrets retain their
historical behavior and are never overwritten.

Policy bytes select a new content-addressed config; formatting changes affect the
config name, not token derivation. Derived secret names include stack, a hash of
deployment identity, protocol, key version, client and generation. Ownership labels
bind the full deployment and master Swarm ID. Matching secrets are reused without
reading their values; conflicts stop deployment. An unchanged deployment or
permission-only edit does not create a token-generation service.
Resource names longer than Swarm's 64-character limit are shortened using a hash
of the full name. Existing names within the limit remain unchanged, including
previously reserved master identities and tokens.

When tokens are missing, one temporary generator is pinned to the manager reached
by the context (including SSH). It has only the policy and active master, no app
networks, backend credentials, ports or Docker socket. Inherited health checks
and logging are disabled. Non-TTY exec output is checked for a successful exit and
exact envelope before passing it from process memory to secret creation stdin.
Broker token and master bytes never enter service specs, config files, labels,
environment files or logs. Extra app database URIs deliberately enter service
environments; keep this separate from core token handling. Client secrets mount
at stable paths. Files, Notes, Chess and Sudoku mounts are readable only
by UID/GID 10001. No master is mounted into applications.

For a fresh secure stack, broker policy/key/TLS readiness converges before consumers
start. For an existing tokenless stack, the helper upgrades the broker in explicit
none mode while retaining legacy HTTP 8080, rolls consumers onto authenticated
HTTPS 8443, checks readiness, then enables token enforcement and removes legacy
HTTP. This migration retains the old exposure until final cutover. An installation
already enforcing tokens never enters none mode. A failed stage stops the command;
there is no automatic downgrade. Rerunning resumes from reusable resources.

Policy additions/expansions reach all broker replicas before consumers. Removed
or disabled core clients have their consumers scaled to zero. Extra apps keep
previously injected database credentials until separately updated or stopped;
revoking a broker token does not revoke database access. The helper waits
for task specifications and available container health, then runs a separate
short-lived readiness probe against every broker and first-party consumer task.
Final acceptance verifies trusted TLS, 401 without authentication and 403 for
listing/forbidden pairs against every broker replica directly (preserving TLS
hostname verification). These probes never call an allowed provisioning endpoint.
The probe helper has CA trust and at most one app token, no master key.

## Explicit legacy operation

`BROKER_AUTH_MODE=none make deploy` selects tokenless discovery and omits policy,
key, client-secret and PKI preparation/mounts. Extra app deployment fetches URIs over
private HTTP and stops on fetch failure. No token files are needed.
An existing enforcing installation is protected against downgrade even if none
is selected: a deliberate security rollback requires a separately reviewed manual
procedure, not automatic recovery. Broker none mode warns once and ignores any
client/token query parameters. Health remains unauthenticated in both modes.

## Rotation, revocation and recovery

For a client rotation, increment its generation and set accepted_generations to
old and new values. Deploy, verify consumer convergence, then remove the old
value and deploy again. For compromise response, remove acceptance first and
accept a controlled interruption. Removing a client or setting enabled: false
revokes it on every converged broker; original app mappings are also stopped.

For a master rotation, choose a new key_id and accepted_key_ids containing old
and new IDs. Deploy to create the new Swarm-only master and distribute derived
app tokens. After convergence, remove the old ID and deploy again. Absent overlap
fields, only current key/generation is accepted. Up to four unique values including
the active value are permitted, to keep overlap bounded. Ordinary policy edits
require no token rotation. Never restore revoked policy/secrets during rollback.

Do not delete old secrets/configs during deployment. Garbage collection is a
separate, reference-aware operation, including running service tasks and intended
rollback state. Back up Swarm manager state securely as well as PostgreSQL and
Valkey AOF/ACL state. Losing a master requires a new version and token redistribution,
not recreating application databases. Revoke and rotate already-issued database
credentials separately when needed: broker token revocation does not revoke them.
Bearer tokens remain replayable within their current grants if stolen.

## Verification

`go test ./cmd/infra-helper -v` runs isolated fake-Docker deployment
and Go PKI setup checks: bootstrap/redeploy, permission-only changes, added clients, failed/truncated
or interrupted generation, partial state, lost/replaced masters, custom remote
context, rotations/revocation, staged upgrades, ownership conflicts and explicit
none mode, internal CA setup/reuse, interrupted certificate publication and missing
PKI inputs. Fixtures consume secret stdin without retaining it. `bash -n deploy.sh`
and `make config` validate syntax/interpolation without a live daemon.

A disposable Swarm acceptance run is still required before production release:
fresh bootstrap, migration, repeated deploys, backend-side-effect denial, revocation
on every replica, verified TLS/renewal, worker health and helper cleanup. Audit
specs/logs for secrets and verify master mounts remain confined to the broker and
temporary generator. Ordinary source validation does not deploy to production.
