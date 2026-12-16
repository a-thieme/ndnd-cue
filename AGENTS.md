# AGENTS.md

Orientation for coding agents working on `ndnd-cue`.

## Purpose and roles

`ndnd-cue` carries CUE-typed application payloads in signed NDN Data.

- **Publisher** reads context CUE files, extracts each `name` field, and signs one immutable context Data per context. Its Content is the exact CUE source bytes. One context version is one byte string.
- **Producer peer** is an application participant. It fetches contexts by name, builds its `semantic.Policy` from the application policy plus fetched contexts, generates typed payloads, and signs application Data with its application role.
- **Consumer peer** is an application participant. It bootstraps the same way, authenticates received Data before using it, and validates the original Content against the resolved context.

The publisher role is distinct from application-message signer roles.

## Naming conventions

- Context names use `/semantic-context/<kind>/v=<n>`, for example `/semantic-context/robots/v=1`. `v=1` is an NDN typed version component, not a generic string component. Name equality is typed.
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
  - `(*Policy).Resolve`, `Generate`, `Validate`, `ValidateData`
- `exchange/`: signed application Data exchange gates.
  - `MakeData(policy *semantic.Policy, name encoding.Name, seed []byte, signer ndn.Signer) (*ndn.EncodedData, error)`
  - `Receive(policy *semantic.Policy, expected encoding.Name, data ndn.Data, covered encoding.Wire, verify func(ndn.Data, encoding.Wire) error) ([]byte, error)`
- `context/`: context publishing, trust verification, fetching, and peer bootstrap.
  - `NewPublisher(signer ndn.Signer) (*Publisher, error)`
  - `(*Publisher).PublishFiles(paths ...string) ([]Published, error)`
  - `type FetchFunc func(name encoding.Name, canBePrefix bool) (ndn.Data, encoding.Wire, error)`
  - `NewFetcher(anchor ndn.Data, lvsTLV []byte, fetch FetchFunc) (*Fetcher, error)`
  - `(*Fetcher).Verify(data ndn.Data, covered encoding.Wire) error`
  - `(*Fetcher).Fetch(name encoding.Name) ([]byte, error)`
  - `Bootstrap(fetcher *Fetcher, policy []byte) (*semantic.Policy, error)`
  - Errors: `ErrUntrusted`, `ErrSignature`, `ErrSchema`, `ErrName`, `ErrContext`
- `examples/`: context CUE files (`warehouse.cue`, `aerial.cue`), `policy.cue`, `demo.lvs` and compiled `demo.lvs.tlv`, plus the `local/` example.

## Running examples

From the repository root:

```sh
go run ./examples/local
```

The example starts a private `ndnd` forwarder with a temporary Unix socket, temporary `HOME`, and cache disabled; `ndnd` must be on `PATH`. It generates ephemeral in-memory keys and certificates, runs the publisher, then a producer peer and consumer peer that each bootstrap contexts by name only through the forwarder. It prints one line per accepted or rejected outcome, cleans up the forwarder and temporary files, and exits non-zero if an outcome differs.

The LVS bytes are reproducible from source with the build-time Python tool:

```sh
pyndntools compile-lvs examples/demo.lvs -o examples/demo.lvs.tlv
```

## Config files

No configuration files exist yet. Enrollment configuration arrives in a later checkpoint.

## Invariants not to break

- Context Data is immutable: one version is one exact CUE byte string; republishing different bytes under the same name fails.
- Peers build policies from application policy CUE plus fetched contexts. They do not read context schema files or embed schema bytes.
- Publisher is the only component that reads context CUE files.
- Trust checks run before CUE compilation and before any context bytes are returned.
- CUE never grants trust. Keep the publisher role distinct from application-message signer roles.
- Do not add an unconditional trust verifier callback.
- Do not weaken `semantic.Policy.Validate`: raw required-field presence, closed structs, duplicate-key rejection, typed names, `_` and `%5F` handling, and policy overlap/ambiguity rejection are covered by the external verify-tests module.

## Current status and next steps

Checkpoint 1 provides context publish/fetch, external verification tests, local example, and these notes. The live NDN Testbed runner was dropped. Next steps are the enrollment tool and simulator-matched context schemas.
