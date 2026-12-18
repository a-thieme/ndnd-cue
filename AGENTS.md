# AGENTS.md

## Purpose and roles

`semantic-context` carries CUE-typed JSON in signed NDN Data. Both peers configure their policies from local files:

- A **producer** generates a concrete message from a JSON seed, signs the application Data with its role key, and serves the Data and its certificate.
- A **consumer** requests a specific Data name, authenticates the packet, and validates its original Content against the selected message definition.

The coordinator signs tasks. Robots sign results (including peer answers), peer messages and semantic NACKs. The demo participant has a valid certificate but no application signing authority.

**Both peers must load byte-identical context files and the same policy.** Context integrity is the repository and deployment's responsibility. Pin the same revision on each side. Changing a versioned context's meaning requires coordinating the new version and rules. Data authentication cannot detect divergent local files.

## Naming and application policy

`semantic.LoadDir(dir)` reads `policy.cue` and every other `.cue` file directly in `dir` as standalone context sources. Each context declares a unique `name` and top-level message definitions. `examples/robot_factory_floor.cue` defines the stage-2 warehouse application `/semantic-context/robot-factory-floor/v=1`. Its comments cite the simulator and world sources.

- Each policy rule has three concrete strings: `data_name`, `context`, `message`. `message` must match `^#[A-Za-z][A-Za-z0-9_]*$` and identify a top-level struct definition of that context. Never treat a user-supplied message as an arbitrary CUE path.
- Names use typed NDN components: `v=1` is not the generic string `v=1`. Rules match whole names; `_` matches exactly one component. `%5F` and `%2A` are literal underscore and asterisk. Reject overlapping rules even if their target definitions agree.
- `examples/policy.cue` has five literal robot IDs for each of `/sim/robots/<id>/task` and `/sim/robots/<id>/result`. For example, `/sim/robots/team1%5Fcarrier/task` selects `#CarrierTask`. The role variants are `#CarrierTask`, `#ObserverTask`, `#ArmTask`, `#CarrierReply`, `#ObserverReply`, `#ArmResult`. `/sim/robots/_/peer` selects `#PeerMessage`; `/sim/robots/_/nack` selects `#Nack`.
- The role definitions narrow each role's tasks and replies. CUE does not compare a result's exact ID to the name component or authorize a particular peer pairing. The demo LVS authorizes by role, not individual robot.
- Carrier and observer messages are hard-coded and minimal, in place at the top of the context. `#CarrierTask` is a union of closed one-task definitions (`#GoTo`, `#PickUpBin`, `#DropOffBin`) discriminated by `task`; `#CarrierReply` is `{result}`. `#ObserverTask` is `#CheckSlot | #FindBin`; `#ObserverReply` is `found` with `bin` and `slot`, or `empty_slot`/`not_found`. `previous_failure` is one failure result or `rejected`; `#Nack` is a bounded `{path, reason}` list. Add a carrier or observer task as a new closed definition plus a union entry; union errors are vague by design. Replies carry no robot IDs, free text or telemetry. Arm and peer messages keep the legacy `#Task[skill]` forms; register new arm forms there and in `#ArmSkill`. Lookups and guards may be incomplete until they meet a document. Validate definitions for definite errors at load time without requiring concreteness. Preserve closed structures, bounded lists, text and numbers, world-specific IDs and float-compatible integral counts. Keep raw tool telemetry off the wire; use the closed observation projection (arm results only).

## Trust and validation order

CUE validates content; it does not establish trust. Local policy compilation happens at startup. For each incoming application packet:

1. `exchange.Receive` checks the expected typed name, keyed signature and signed bytes, and requires a verifier.
2. `trust.Verifier.Verify` resolves the signer certificate and checks the Data signature over the supplied covered bytes. It verifies the certificate chain to the pinned anchor, checking certificate types, names, validity and signatures. A key locator may be a key name or a full certificate name; a full name must match the resolved certificate exactly.
3. The compiled LVS schema must authorize each certificate link and the signer for the Data name.
4. Only then does `Policy.ValidateData` check the original Content with the resolved CUE definition. Return no bytes on any failure.

Always pass Data and `SigCovered` from the same ndnd callback or decode. Never add unconditional trust callbacks. The only exception is `engine.SetCmdSec` validation of forwarder route-management responses, not application Data or certificates.

`Policy.Generate` can fill schema literals and defaults before signing. `Policy.Validate` never regenerates received content: required fields must be present in the original JSON, even in nested objects and lists. Preserve duplicate-key rejection, closed structs and raw-presence checks.

## Layout and Go API

- `semantic/`: `LoadDir(dir)`, `Load(contextPaths, policyPath)` and `LoadSources(contexts, policy)` return `(*Policy, error)`. `Resolve(name)` returns the context name; `ResolveMessage(name)` returns `(encoding.Name, string, error)`. `Generate`, `Validate`, `ValidateData` use the selected rule's definition. `*InvalidJSON` distinguishes JSON errors from schema errors. `Rules()` returns an ordered snapshot of `Rule{DataName, Context, Message}`; `Sources()` returns exact sources keyed by canonical context name.
- `exchange/`: `MakeData(policy, name, seed, signer)` generates before signing. `Receive(policy, expected, data, covered, verify)` returns validated Content or an error.
- `trust/`: `NewVerifier(anchor, lvsTLV, fetch)` takes a root certificate, compiled LVS bytes and `FetchFunc(name encoding.Name, canBePrefix bool) (ndn.Data, encoding.Wire, error)` for certificate requests. Pass `verifier.Verify` to `Receive`; use `errors.Is` with `ErrUntrusted`, `ErrSignature`, `ErrSchema`.
- `examples/`: context, policy, `demo.lvs` and its compiled `demo.lvs.tlv`, `local/` and `peer/` commands, strict `config.LoadPeerConfig`, shared engine, credential and route helpers in `internal/runner/`.
- `cmd/semval/`: local JSON-lines validator for non-Go agents. No NDN transport or signature verification.
- `enroll/` and `cmd/enroll/`: NDNCERT DNS-01 enrollment, minimal Cloudflare TXT client, certificate verification and keychain persistence.

## Commands and configuration

Run from the repository root with Go 1.26+:

```sh
go build ./...
go vet ./...
go run ./examples/local
go run ./cmd/semval serve --contexts examples
```

The local demo requires `ndnd` on `PATH`. It uses a private forwarder (temporary Unix socket and HOME, cache disabled), ephemeral credentials, and producer and consumer engines. It expects four accepted messages (navigate, collect, result, peer), a CUE rejection for observer `carry`, and an LVS rejection for a participant-signed task. It exits non-zero on mismatch and cleans up.

`semval` accepts one JSON object per stdin line. `validate` takes `data_name` and `content` (raw JSON string), returning `context` and `message`. `context_for` takes `data_name`, returning `name`, `message` and exact `source`. `context` takes `name`, returning `name` and `source`. `list` returns ordered `rules` and sorted `contexts`. Replies include `ok`; failures include `kind` (`no_rule`, `invalid_json`, `schema`), `error`, `violations` (for `invalid_json` and `schema`: up to five `{path, reason}`, reason one of `missing`, `not_allowed`, `out_of_bounds`, `wrong_type`, `invalid_value`, `conflict`), `context` (null if unresolved) and `message` when resolved. Keep the stream usable after bad input.

Copy `peer.example.yaml` to ignored `peer.yaml`, fill in placeholders, then run `go run ./examples/peer -config peer.yaml`. Required: `forwarder` (Unix socket path, `unix:///path` or `wss://` URL), `keychain_dir`, `signer_identity`, `trust_anchor_cert` (Data TLV or PEM), `lvs_tlv`, `contexts_dir`, `mode` and `data_name`. Paths are relative to the working directory. `produce` requires `seed_file`, announces the message and certificate routes, serves until interrupted and withdraws on exit. `consume` prints validated JSON or exits non-zero with a rejection. Reject placeholders and unknown YAML fields before network use.

Regenerate the checked-in LVS schema with `pyndntools compile-lvs examples/demo.lvs -o examples/demo.lvs.tlv`.

## Enrollment invariants

Copy `enroll.example.yaml` to ignored `enroll.yaml`, replace placeholders and run `go run ./cmd/enroll -config enroll.yaml`. Fields: `ca_root_cert`, `testbed_url`, `domain`, `cloudflare.api_token`, `cloudflare.zone_id`, optional `cloudflare.api_base`, `resolvers`, `keychain_dir`, `timeout`. The CA root is NDNCERT CA trust only, separate from application trust anchors. Check the Testbed root's expiry (2026-12-31) before live use.

- Enroll one `/ndn/<domain>` per invocation. Require TLS on production endpoints. Validate config before network use. Never log tokens, zone IDs, request headers, response bodies or raw config; scrub Cloudflare HTTP errors.
- Only write `_ndncert-challenge.<domain>`. Preserve `ChallengeDns` semantics: validate record names, create once for `need-record`, never create for `wrong-record`, and answer `"ready"` only after joined TXT resolution exactly equals the expected value.
- Clean up only server IDs created by this run with a fresh bounded context on success and failure. Never delete pre-existing records.
- Verify issued certificate name, identity, key, public key, validity and signature directly against the configured root. Insert the certificate before the key.

## Repository rules

Use Go with stock CUE and ndnd. Keep `if` bodies on separate lines. Keep tests and fixtures in the external `verify-tests` module (`go test ./...` there), not this repository. Never track local paths, real configs (`peer.yaml`, `enroll.yaml`, `*.local.yaml`), keys, keychains, certificates, logs or build binaries. Keep this file and README.md aligned with behavior.
