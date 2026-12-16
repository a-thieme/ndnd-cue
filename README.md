# ndnd-cue

CUE-typed semantic contexts published and fetched as signed NDN Data, with typed payload exchange between application peers.

```sh
go run ./examples/local
```

Requires Go 1.26+ and `ndnd` on `PATH`. The local example starts a private forwarder, publishes the contexts under `examples/`, bootstraps producer and consumer peers by context name only, prints accepted and rejected outcomes, and cleans up.

Copy `enroll.example.yaml` to an untracked `enroll.yaml`, replace the placeholders (including the CA root certificate, Testbed WSS URL, domain, Cloudflare credentials, and keychain directory), then run:

```sh
go run ./cmd/enroll -config enroll.yaml
```

See [AGENTS.md](AGENTS.md) for roles, naming, trust checks, the public Go API, enrollment invariants, and next steps.
