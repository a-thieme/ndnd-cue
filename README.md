# semantic-context

`semantic-context` carries JSON messages in signed NDN Data. A local CUE policy selects a message definition by Data name. The signature, certificate chain and LVS schema establish **who may sign that name**; CUE checks **what the message says**.

## Try the signed exchange

From the repository root, with Go 1.26+ and `ndnd` on `PATH`:

```sh
go run ./examples/local
```

The demo starts a private forwarder and two peers with temporary keys. It accepts two coordinator tasks, a carrier result and a carrier peer message. CUE rejects an unknown `carry` task; LVS rejects a carrier signing a valid task under the coordinator's prefix. A different outcome causes a non-zero exit.

```text
accepted: /sim/robots/coordinator/task/1 -> #Task
accepted: /sim/robots/coordinator/task/2 -> #Task
accepted: /sim/robots/team1%5Fcarrier/result/1 -> #Reply
accepted: /sim/robots/team1%5Fcarrier/peer/2 -> #PeerMessage
rejected by CUE: /sim/robots/coordinator/task/3 -> #Task
rejected by LVS: /sim/robots/coordinator/task/4 -> #Task
```

## Factory-floor policy

Both peers load [examples/policy.cue](examples/policy.cue) and [examples/robot_factory_floor.cue](examples/robot_factory_floor.cue) with `semantic.LoadDir("examples")`. **Deploy byte-identical context files and the same policy to both peers.** The repository is responsible for context integrity. A signature authenticates the Data, not the local schema.

The producer names each message `/sim/robots/<producerID>/<type>/<seq>`, sharing one sequence across its message types. The four rules select `/semantic-context/robot-factory-floor/v=1`:

| Data name pattern | Message |
|---|---|
| `/sim/robots/_/task/_` | `#Task` (`#CarrierTask \| #ObserverTask \| #ArmTask`) |
| `/sim/robots/_/result/_` | `#Reply` (`#CarrierReply \| #ObserverReply \| #ArmResult`) |
| `/sim/robots/_/peer/_` | `#PeerMessage` |
| `/sim/robots/_/nack/_` | `#Nack` (semantic rejection reply) |

`_` matches one typed component, `%5F` encodes a literal underscore, and `v=1` is a typed version. Rules match complete names and cannot overlap. The demo LVS binds `/sim/robots/<producerID>` to the matching `/demo/<producerID>` signing identity.

Read the context from the message selected by policy. Carrier and observer messages are hard-coded and minimal, written in place at the top of the context. `#CarrierTask` is a union of closed definitions discriminated by `task`: `#GoTo` (`x`, `y` on the floor, 0..23 by 0..14), `#PickUpBin` (`bin`, `slot`) and `#DropOffBin` (`bin`, `at` one of `DOCK`, `DOCK-2`, `WORKCELL`). A retry task may carry `previous_failure`, one of the carrier's failure results or `rejected`. The carrier answers `#CarrierReply`, `{result}` with `done`, `bin_not_found`, `wrong_bin`, `path_blocked` or `gripper_fault`. `#ObserverTask` is `#CheckSlot` (`slot`) or `#FindBin` (`bin`); `#ObserverReply` is `{result: "found", bin, slot}`, `{result: "empty_slot"}` or `{result: "not_found"}`. `#BinId` and `#SlotId` are fixed lists of the stage-2 world's 28 bins and 105 slots. Messages carry no free text, robot IDs or telemetry; the Data name and signature say who sent them. A `#Nack` is a list of up to five `{path, reason}` violations. Because a task is one of a union, a rejected task gets a vaguer CUE error and violation list than a single form would. Arm and peer messages keep the legacy `skill`/`subtask`/`detail`/`text` fields for now. CUE checks the union's payload shapes; it does not decide which recipient should perform a task or compare any payload ID to the name.

To add a carrier task, write a closed definition next to `#GoTo` with a `task!` literal and its fields, then add it to the `#CarrierTask` union. Keep the bin and slot lists in sync with the stage-2 world.

## Local validation for non-Go agents

`semval` uses the same files without NDN transport or sender authentication:

```sh
go run ./cmd/semval serve --contexts examples
```

Send one JSON object per stdin line. For example:

```json
{"op":"validate","data_name":"/sim/robots/coordinator/task/1","content":"{\"task\":\"go_to\",\"x\":12.2,\"y\":9.83}"}
```

```json
{"context":"/semantic-context/robot-factory-floor/v=1","message":"#Task","ok":true}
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
