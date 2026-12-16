# ndnd-cue

CUE-typed semantic contexts published and fetched as signed NDN Data, with typed payload exchange between application peers.

```sh
go run ./examples/local
```

Requires Go 1.26+ and `ndnd` on `PATH`. The local example starts a private forwarder, publishes the contexts under `examples/`, bootstraps producer and consumer peers by context name only, prints accepted and rejected outcomes, and cleans up.

See [AGENTS.md](AGENTS.md) for roles, naming, trust checks, the public Go API, invariants, and next steps.
