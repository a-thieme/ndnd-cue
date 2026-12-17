# ndnd-cue

CUE-typed semantic contexts published and fetched as signed NDN Data, with typed payload exchange between application peers.

Run the self-contained local demo (requires Go 1.26+ and `ndnd` on `PATH`):

```sh
go run ./examples/local
```

The local example starts a private forwarder, publishes the seven example contexts, has producer and consumer peers fetch contexts by name only, prints accepted and rejected outcomes, and cleans up.

The example policy maps `/a/command` and `/sim/robots/_/task` to `/semantic-context/robot-tasks/v=1`, defined in [examples/robot_task.cue](examples/robot_task.cue).

## Local validation for non-Go agents

`cmd/semval` lets clients such as the Python robot simulator validate all seven message types without a forwarder. It loads `policy.cue` and context files locally and does not authenticate senders.

```sh
go run ./cmd/semval serve --contexts examples
```

Send one JSON object per stdin line. Each stdout line contains `ok` and either the fields below or `kind` (`no_rule`, `invalid_json`, `schema`), `error`, and `context` (null if unresolved).

| `op` | Other request fields | Success fields |
|---|---|---|
| `validate` | `data_name`, `content` (raw JSON as a string) | `context` |
| `context` | `name` | `name`, `source` (exact CUE) |
| `context_for` | `data_name` | `name`, `source` |
| `list` | none | `rules`, `contexts` |

## Network examples

To run against your own forwarder or a Testbed WSS face, copy an example config to its ignored local name, replace every placeholder, and pass the local file:

```sh
cp publisher.example.yaml publisher.yaml   # edit placeholders, then:
go run ./examples/publisher -config publisher.yaml

cp peer.example.yaml peer.yaml             # edit placeholders (mode produce/consume), then:
go run ./examples/peer -config peer.yaml
```

`examples/publisher` publishes the configured context files, announces their prefixes, serves until interrupted, and withdraws on exit. `examples/peer` fetches contexts by name, then either produces and serves one Data packet (`produce`, with a JSON seed file) or fetches, validates, and prints one message (`consume`). Placeholder configs are rejected before network use.

To enroll one identity `/ndn/<domain>`, copy `enroll.example.yaml` to the ignored `enroll.yaml`, replace every placeholder, and run:

```sh
go run ./cmd/enroll -config enroll.yaml
```

See [AGENTS.md](AGENTS.md) for roles, naming, trust checks, the public Go API, config fields, invariants, and current status.
