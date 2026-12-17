# AGENTS.md

Orientation for coding agents working on `ndnd-cue`.

## Purpose and roles

`ndnd-cue` carries CUE-typed application payloads in signed NDN Data.

- **Publisher** reads context CUE files, extracts each `name` field, and signs one immutable context Data per context. Its Content is the exact CUE source bytes. One context version is one byte string.
- **Producer peer** is an application participant. It fetches contexts by name, builds its `semantic.Policy` from the application policy plus fetched contexts, generates typed payloads, and signs application Data with its application role.
- **Consumer peer** is an application participant. It fetches contexts and builds its policy the same way, authenticates received Data before using it, and validates the original Content against the resolved context.

The publisher role is distinct from application-message signer roles.

## Naming conventions

- Context names use `/semantic-context/<kind>/v=<n>`, for example `/semantic-context/robot-tasks/v=1`. `v=1` is an NDN typed version component, not a generic string component. Name equality is typed.
- Application policy CUE maps `data_name` to `context`. Rules match whole names and cannot overlap or be ambiguous.
- In `data_name`, `_` matches exactly one typed component. `%5F` is a literal underscore; `%2A` is a literal asterisk.
- The requested context name, fetched Data name, and CUE-declared `name` must be equal as typed NDN names.

## Trust model and order of checks

CUE validates payload shape; it does not establish who sent a packet.

Fetching a context checks, in order, before compiling CUE:

1. Fetch the Data and verify its signature.
2. Verify the signer certificate chains to the configured trust anchor. No unconditional verification callback is accepted.
3. Check compiled LVS trust schema authorization for the context name; the rule requires the publisher role.
4. Check requested name == Data name == CUE-declared name, using typed component equality.
5. Compile the context CUE.

Any failure returns an error, no bytes, and no compiled CUE. `semantic.Policy.Validate` intentionally checks the raw payload: required fields must already be present, defaults are not filled, structs are closed, and duplicate keys are rejected. `Policy.Generate` fills schema literals and defaults before signing. `exchange.Receive` checks the expected name, invokes trust verification on the received Data and signed bytes, then validates the original Content without regeneration.

## Repo layout and public Go API

- `semantic/`: CUE context compilation, policy resolution, generation, and raw validation.
  - `Load(contextPaths []string, policyPath string) (*Policy, error)`
  - `LoadSources(contexts [][]byte, policy []byte) (*Policy, error)`
  - `ContextName(source []byte) (encoding.Name, error)`
  - `PolicyContexts(source []byte) ([]encoding.Name, error)`
  - `(*Policy).Resolve`, `Generate`, `Validate`, `ValidateData`; `*InvalidJSON` distinguishes JSON errors from schema failures.
  - `(*Policy).Rules() []Rule` and `(*Policy).Sources() map[string]string` return snapshots of policy patterns and exact context sources.
- `exchange/`: signed application Data exchange gates.
  - `MakeData(policy *semantic.Policy, name encoding.Name, seed []byte, signer ndn.Signer) (*ndn.EncodedData, error)`
  - `Receive(policy *semantic.Policy, expected encoding.Name, data ndn.Data, covered encoding.Wire, verify func(ndn.Data, encoding.Wire) error) ([]byte, error)`
- `context/`: context publishing, trust verification, fetching, and policy context fetching.
  - `NewPublisher(signer ndn.Signer) (*Publisher, error)`
  - `(*Publisher).PublishFiles(paths ...string) ([]Published, error)`
  - `type FetchFunc func(name encoding.Name, canBePrefix bool) (ndn.Data, encoding.Wire, error)`
  - `NewFetcher(anchor ndn.Data, lvsTLV []byte, fetch FetchFunc) (*Fetcher, error)`
  - `(*Fetcher).Verify(data ndn.Data, covered encoding.Wire) error`
  - `(*Fetcher).Fetch(name encoding.Name) ([]byte, error)`
  - `FetchContexts(fetcher *Fetcher, policy []byte) (*semantic.Policy, error)`
  - Errors: `ErrUntrusted`, `ErrSignature`, `ErrSchema`, `ErrName`, `ErrContext`
- `examples/`: context CUE files, `policy.cue`, `demo.lvs` and compiled `demo.lvs.tlv`, the self-contained `local/` demo, the config-driven `publisher/` and `peer/` commands, shared config loading/validation in `config/`, and shared runtime helpers in `internal/runner/`. Each context matches an agent-to-agent JSON message in Syldavian/Robot-UAV-Simulator (`main` 0e8d152a, `drone` d076fff8); each file's header cites the simulator source it follows.

  | File | Context name | Simulator message |
  |---|---|---|
  | `robot_task.cue` | `/semantic-context/robot-tasks/v=1` | coordinator → robot task (`main`) |
  | `robot_result.cue` | `/semantic-context/robot-results/v=1` | robot → coordinator result, success and error paths (`main`) |
  | `peer_message.cue` | `/semantic-context/peer-messages/v=1` | robot → robot peer message (`main`) |
  | `aerial.cue` | `/semantic-context/drones/v=1` | airlift or ferry order to a drone (`drone`) |
  | `drone_report.cue` | `/semantic-context/drone-reports/v=1` | drone → coordinator report (`drone`) |
  | `airlift_request.cue` | `/semantic-context/airlift-requests/v=1` | airlift request to the drone coordinator (`drone`) |
  | `airlift_task.cue` | `/semantic-context/airlift-tasks/v=1` | warehouse → drone coordinator `airlift_bin` task (`drone`) |

  Schema conventions: `!` marks fields the simulator always sends, `?` fields it sends conditionally; structs are closed; numeric fields use `number` because the simulator's protobuf Struct transport turns every number into a float. Replies, notifications and plan updates are not modelled yet.
- `enroll/`: NDNCERT DNS-01 enrollment logic (config, minimal Cloudflare TXT client, DNS challenge callback/polling/cleanup, issued-certificate verification, keychain persistence).
- `cmd/semval/`: local JSON-lines validation service for non-Go agents such as the Python robot simulator. It uses `semantic`, not NDN transport or signature verification.
- `cmd/enroll/`: thin CLI: `go run ./cmd/enroll -config enroll.yaml` (or a positional config path).
- `examples/config/`: strict YAML config loaders for the example commands: `LoadPublisherConfig(path) (*PublisherConfig, error)` and `LoadPeerConfig(path) (*PeerConfig, error)`. Both validate required fields, forwarder/NDN name syntax, and reject placeholder values before network use.
- Root example configs: `enroll.example.yaml`, `publisher.example.yaml`, and `peer.example.yaml` (placeholder-only; copy to ignored local names).

## Running semval

Run `go run ./cmd/semval serve --contexts examples` or build with `go build ./cmd/semval`. The directory contains `policy.cue` and one `.cue` file per context. Send one JSON object per stdin line; stdout returns one JSON object per request.

| `op` | Other request fields | Reply with `ok: true` |
|---|---|---|
| `validate` | `data_name`, `content` (raw JSON string) | `context` |
| `context` | `name` | `name`, exact CUE `source` |
| `context_for` | `data_name` | `name`, exact CUE `source` |
| `list` | none | `rules` in policy order, sorted `contexts` |

Failures return `ok: false`, `kind` (`no_rule`, `invalid_json`, or `schema`), `error`, and `context` (null if unresolved). A bad request does not end the stream.

## Running examples

From the repository root, the local demo is self-contained:

```sh
go run ./examples/local
```

The example starts a private `ndnd` forwarder with a temporary Unix socket, temporary `HOME`, and cache disabled; `ndnd` must be on `PATH`. It generates ephemeral in-memory keys and certificates, runs the publisher, then a producer peer and consumer peer that each fetch contexts by name only through the forwarder. It prints one line per accepted or rejected outcome (seven accepted context messages and four rejections), cleans up the forwarder and temporary files, and exits non-zero if an outcome differs.

For a real forwarder or Testbed WSS face, copy the examples to ignored local configs, fill in the placeholders, and run:

```sh
cp publisher.example.yaml publisher.yaml
go run ./examples/publisher -config publisher.yaml

cp peer.example.yaml peer.yaml
go run ./examples/peer -config peer.yaml
```

`examples/publisher` publishes every `context_files` entry under its CUE-declared name (or under the optional `routable_prefix` prepended to the declared name), stores its signer certificate, announces the `Expose` prefixes with `OnError`, serves until interrupted, and withdraws on exit. `examples/peer` loads the keychain identity, trust anchor, compiled LVS schema, and application policy, fetches contexts by name through the configured forwarder, and then either:

- `mode: produce`: reads the JSON seed file, calls `exchange.MakeData` for `data_name` using `signer_identity`, serves the Data and its certificate, and prints the data name until interrupted (withdrawing on exit).
- `mode: consume`: fetches `data_name`, calls `exchange.Receive` with the fetcher verifier, and prints the validated JSON or a rejection layer with non-zero exit.

The publisher and peer commands accept either a `wss://` forwarder URL or a Unix socket path (`unix:///path` or a bare path). Config files are strict YAML; placeholder values are rejected before any network use.

To enroll one identity `/ndn/<domain>` through the configured CA, copy `enroll.example.yaml` to an untracked config, replace every placeholder, and run:

```sh
go run ./cmd/enroll -config enroll.yaml
```

Enrollment uses stock NDNCERT DNS-01, writes only the TXT record at `_ndncert-challenge.<domain>` through Cloudflare, confirms exact TXT resolution, and deletes only server IDs it created, on success and failure. It validates the issued certificate identity, key, public key, validity, and signature directly against the configured CA root before saving to the keychain; the certificate is inserted before the key. TLS is required on production endpoints (`wss://`, `https://`).

Key locators may be a key name or a full certificate name (NDN Testbed certificates use the latter). Both the enrollment verifier and the context fetcher accept either form; a full certificate name must equal the resolved certificate's name exactly.

The LVS bytes are reproducible from source with the build-time Python tool:

```sh
pyndntools compile-lvs examples/demo.lvs -o examples/demo.lvs.tlv
```

## Config files

All three examples are placeholder-only and rejected until filled in; keep every real/local config untracked.

- `enroll.example.yaml` → ignored `enroll.yaml` for `go run ./cmd/enroll -config enroll.yaml`. Fields: `ca_root_cert`, `testbed_url`, `domain`, `cloudflare.api_token`, `cloudflare.zone_id`, optional `cloudflare.api_base`, `resolvers`, `keychain_dir`, and `timeout`.
- `publisher.example.yaml` → ignored `publisher.yaml` for `go run ./examples/publisher -config publisher.yaml`. Fields: `forwarder` (Unix socket path or `wss://` URL), `keychain_dir`, `signer_identity`, `context_files` list, and optional `routable_prefix`.
- `peer.example.yaml` → ignored `peer.yaml` for `go run ./examples/peer -config peer.yaml`. Fields: `forwarder`, `keychain_dir`, `signer_identity`, `trust_anchor_cert` (NDN Data TLV or PEM), `lvs_tlv`, `policy`, `mode` (`produce` or `consume`), `data_name`, and `seed_file` (required in produce mode).

Local configs (`enroll.yaml`, `publisher.yaml`, `peer.yaml`, `*.local.yaml`), keychain directories, keys, certificates, logs, and binaries are ignored by `.gitignore` and must stay untracked. The CA root certificate is NDNCERT CA trust only, separate from application trust anchors and semantic contexts.

## Invariants not to break

- Context Data is immutable: one version is one exact CUE byte string; republishing different bytes under the same name fails.
- Peers build policies from application policy CUE plus fetched contexts. They do not read context schema files or embed schema bytes.
- Only the publisher reads context CUE files in NDN exchanges. The standalone `semval` service reads local files outside that trust model.
- Trust checks run before CUE compilation and before any context bytes are returned.
- CUE never grants trust. Keep the publisher role distinct from application-message signer roles.
- Do not add an unconditional trust verifier callback. The only accept-all callback allowed is `engine.SetCmdSec` validation of forwarder management (route announce) responses; context, certificate and application Data validation must never use one.
- Do not weaken `semantic.Policy.Validate`: raw required-field presence, closed structs, duplicate-key rejection, typed names, `_` and `%5F` handling, and policy overlap/ambiguity rejection are covered by the external verify-tests module.
- Example configs are strict YAML; placeholder values and unknown fields must be rejected before any network use. Keep `publisher.yaml`, `peer.yaml`, `enroll.yaml`, and `*.local.yaml` untracked.
- A configured routable prefix is applied to both the stored/announced Data name and the CUE-declared name; LVS and policy must authorize the resulting prefixed names.
- Enrollment is one identity `/ndn/<domain>` per invocation. Keep `ChallengeDns` callback semantics exact: validate `_ndncert-challenge.<domain>` record names, create once for `need-record`, never create for `wrong-record`, and answer `"ready"` only after joined TXT resolution exactly equals the expected value.
- Enrollment TXT writes are constrained to that single name; never delete pre-existing records or anything not created by the current run. Always clean up created server IDs with a fresh bounded context on success and failure.
- Never log Cloudflare tokens, zone IDs, request headers/response bodies, or raw config; scrub Cloudflare HTTP errors. Validate config placeholders before network use. Verify issued certificate name, key, identity, and chain to the configured root before saving to the keychain.

## Current status and next steps

Checkpoints 1–4 are done. Checkpoint 1 provides context publish/fetch, external verification tests, the local example, and these notes. Checkpoint 2 adds the Go NDNCERT DNS-01 enrollment command, minimal Cloudflare client, certificate verification, keychain persistence, and placeholder example config. The live NDN Testbed runner was dropped. Live enrollment through the Testbed CA with a Cloudflare DNS-01 challenge has been verified: the issued certificate validated a context fetched across the Testbed, and the challenge TXT record was removed afterwards. Checkpoint 3 replaces the example contexts with simulator-matched schemas; every simulator fixture for a modelled message validates in the external verify-tests module. Checkpoint 4 adds application policy rules and LVS role authorization for all seven contexts, the config-driven publisher and peer commands with placeholder-only example configs, and updated docs.

`cmd/semval` supports all seven simulator message types. The policy maps both `/sim/robots/_/task` and `/a/command` to the robot-tasks context; the signed local demo still uses `/a/command`.

Known follow-ups: remaining unmodelled simulator messages (replies, notifications, and plan updates), and the Testbed root certificate expiring 2026-12-31.
