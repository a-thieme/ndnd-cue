# semantic-context

`semantic-context` carries JSON messages in signed NDN Data. A local CUE policy selects a message definition by Data name. The signature, certificate chain and LVS schema establish **who may sign that name**; CUE checks **what the message says**.

## Try the signed exchange

From the repository root, with Go 1.26+ and `ndnd` on `PATH`:

```sh
go run ./examples/local
```

The demo starts a private forwarder and two peers with temporary keys. It accepts two carrier tasks, a carrier result and a peer message. It rejects a `carry` task for an observer at the CUE check, and a valid task signed by a participant rather than the coordinator at the LVS check. A different outcome causes a non-zero exit.

## Factory-floor policy

Both peers load [examples/policy.cue](examples/policy.cue) and [examples/robot_factory_floor.cue](examples/robot_factory_floor.cue) with `semantic.LoadDir("examples")`. **Deploy byte-identical context files and the same policy to both peers.** The repository is responsible for context integrity. A signature authenticates the Data, not the local schema.

All 12 rules select `/semantic-context/robot-factory-floor/v=1`. Each rule also selects a top-level `message` definition:

```cue
{data_name: "/sim/robots/team1%5Fcarrier/task", context: "/semantic-context/robot-factory-floor/v=1", message: "#CarrierTask"}
```

| Data name under `/sim/robots/` | Message |
|---|---|
| `<robot>/task` | `#CarrierTask`, `#ObserverTask` or `#ArmTask` |
| `<robot>/result` | `#CarrierReply`, `#ObserverResult` or `#ArmResult` (observer and arm results also carry peer answers) |
| `_/peer` | `#PeerMessage` |
| `_/nack` | `#Nack` (semantic rejection reply) |

`<robot>` stands for five literal IDs: `team1%5Fcarrier`, `team2%5Fcarrier`, `team1%5Fobserver`, `team2%5Fobserver`, `arm`. `_` matches one typed component, `%5F` is a literal underscore, and `v=1` is a typed version. Rules match complete names and cannot overlap.

Read the context from the message selected by policy. `#CarrierTask` is a plain union of closed definitions written in place at the top of the context: `#GoTo`, `#LookAround`, `#ScanLabel`, `#ReportMove`, `#PickUpBin`, `#DropOffBin`, `#CheckStock`, `#CollectBin` and `#DeliverBin`. The `task` field says which one (`"task": "go_to"`), and each has only the fields that task needs (`x`, `y` inside the building and a unit-length `facing`). Carrier messages have no free text: a task is only structured values, and the receiving agent words its own instruction. `previous_failure` is a closed `#PreviousFailure` (`reason`, optional bin and slot, and a `violation` exactly when the reason is `rejected`). The carrier answers with one `#CarrierReply`: `status` is `succeeded` or `failed`, a `reason` is required exactly when it failed, and `bin_id` and `slot` are optional. A `#Nack` lists up to five `{path, reason}` violations and no error text; the sender re-validates its own message to read the CUE error locally. Telemetry (`transcript`, `provenance`, projected observations) is optional, bounded and kept apart under `_telemetry` near the bottom of the file. Because a task is one of a union, an invalid task is rejected with a violation list that is less specific than a single form's error. Observer, arm and peer messages keep the legacy `skill`/`subtask`/`detail`/`text` fields for now. A reply checks the robot's role, not equality of the exact robot ID with the name component.

To add a carrier task, write a closed definition next to `#GoTo` with a `task!` literal and its fields, then add it to the `#CarrierTask` union (and to `#CarrierReport`'s `task` list). For a multi-step task, copy `#CollectBin` and update `#OperationalSkill`. Keep the bin and slot lists in sync with the stage-2 world.

## Local validation for non-Go agents

`semval` uses the same files without NDN transport or sender authentication:

```sh
go run ./cmd/semval serve --contexts examples
```

Send one JSON object per stdin line. For example:

```json
{"op":"validate","data_name":"/sim/robots/team1%5Fcarrier/task","content":"{\"task\":\"scan_label\"}"}
```

```json
{"context":"/semantic-context/robot-factory-floor/v=1","message":"#CarrierTask","ok":true}
```

| `op` | Other fields | Reply with `ok: true` |
|---|---|---|
| `validate` | `data_name`, `content` (raw JSON string) | `context`, `message` |
| `context` | `name` | `name`, exact CUE `source` |
| `context_for` | `data_name` | `name`, `message`, exact CUE `source` |
| `list` | none | ordered `rules` with `data_name`, `context`, `message`; sorted `contexts` |

Errors return `ok: false`, `kind` (`no_rule`, `invalid_json`, `schema`), `error`, `violations` (for `invalid_json` and `schema`: up to five `{path, reason}`, the structured form of the error), `context` (null if unresolved) and `message` when resolved. A bad request does not end the stream. Validation rejects duplicate keys, missing required fields and fields outside the selected closed definition. It never fills defaults on receipt.

## Run a network peer

Copy [peer.example.yaml](peer.example.yaml) to an ignored config for each peer. Replace all placeholders, set `contexts_dir: examples`, and use the same `data_name` on both sides. Paths are relative to the working directory. Each peer needs a keychain identity, trust anchor, compiled LVS schema and a forwarder (Unix socket or `wss://` URL). The [demo LVS](examples/demo.lvs) uses `/demo` identities; use a schema and anchor matching your own credentials.

```sh
cp peer.example.yaml peer.yaml
# Edit peer.yaml before running:
go run ./examples/peer -config peer.yaml
```

In `produce` mode, set `seed_file` to a JSON document. The peer generates and signs one message, serves it and its certificate, and withdraws the routes on interrupt. In `consume` mode, omit `seed_file`. The peer requests the exact name, verifies the signature, certificate chain and LVS authorization, then validates the original Content. It prints the JSON on success or reports the rejection and exits non-zero.

## Optional NDNCERT DNS-01 enrollment

To enroll one `/ndn/<domain>` identity, copy [enroll.example.yaml](enroll.example.yaml) to `enroll.yaml`, replace the placeholders and run `go run ./cmd/enroll -config enroll.yaml`. The CA root is for enrollment, separate from application trust. Keep configs, keys and certificates untracked. See [AGENTS.md](AGENTS.md) for the Go API and security invariants.
