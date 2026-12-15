# ndnd-cue

```sh
go test -count=1 -v -run '^TestDemo$' ./demo
```

The [Go tutorial](demo/demo_test.go) signs and decodes real ndnd Data in memory.
It needs Go 1.26+ and the module dependencies, not an `ndnd` executable, Python or a simulator.

1. **Accepted:** the coordinator signs a warehouse order and an aerial job. The test prints both generated JSON payloads.
2. **Rejected by CUE:** the same coordinator signs the warehouse order under the aerial Data name.
3. **Rejected by LVS:** a certified participant signs the exact accepted aerial JSON under the same aerial name.

## What to change

- [warehouse.cue](demo/warehouse.cue) and [aerial.cue](demo/aerial.cue) each define a named `#Payload`.
  [policy.cue](demo/policy.cue) separately maps `data_name` to a context. `_` matches one typed component; `%5F` is a literal underscore. Rules match whole names and cannot overlap.
- [demo_test.go](demo/demo_test.go) embeds those files. `semantic.LoadSources` compiles them once.
  `exchange.MakeData` calls `Policy.Generate` to fill literals and defaults before signing.
  `exchange.Receive` checks the expected name, calls the verifier on the received Data and signed bytes, then validates the original Content without filling gaps.
- [demo.lvs](demo/demo.lvs) controls **who** may sign. [trust_test.go](demo/trust_test.go) pins an ephemeral Ed25519 root, checks both role certificates, then verifies each packet signature and its LVS permission. After changing LVS, rebuild the embedded bytes with `pyndntools compile-lvs demo/demo.lvs -o demo/demo.lvs.tlv` (python-ndn 0.5.2, build time only).

**Optional wire check:** `go test -count=1 -tags=integration -v -run '^TestForwarder$' ./demo`
requires `ndnd` on PATH and Unix sockets. Two Go engines exchange the same packets through a private, cache-disabled forwarder. The test compares the wire bytes and verifies the consumer callback's Data and signed bytes.

The task fields are simplified adaptations of Robot-UAV-Simulator's warehouse (`main` at `0e8d152`) and aerial (`drone` at `d076fff`) messages, not a simulator integration. This single-packet demo does not distribute application keys or prevent replay.

## Optional NDN Testbed

**Local only:** `go test -count=1 -tags=testbed,integration -v -run '^TestTestbedLocal$' ./demo`
uses a temporary synthetic ECDSA directory keychain and the private Unix forwarder above.
It exercises signed client registration, the four routed cases and withdrawal, not Testbed authorization or inter-router forwarding.
`-tags=testbed` alone skips the live test unless `NDN_CUE_LIVE=1`.

**Live, with permission:** replace the domain and absolute directory below. The two WSS routers are candidates, not verified endpoints. Use different routers.

```sh
NDN_CUE_LIVE=1 \
NDN_CUE_DOMAIN=demo.example.org \
NDN_CUE_KEYCHAIN=/absolute/path/to/ndnd-keychain \
NDN_CUE_PRODUCER_WSS=wss://suns.cs.ucla.edu/ws/ \
NDN_CUE_CONSUMER_WSS=wss://hobo.cs.arizona.edu/ws/ \
go test -count=1 -timeout=50s -tags=testbed -v -run '^TestTestbed$' ./demo
```

- Provision and verify the Testbed chain **externally**. Use a dedicated ndnd directory with the ECDSA private key for exactly `/ndn/<domain>` and its current `.../KEY/<id>/NDNCERT/<version>` certificate. The loader checks name, validity and public-key match, not the CA chain. Only the producer signs management commands; it can answer a direct fetch of that public certificate without announcing a KEY route. The consumer needs no identity.
- Optional Cloudflare DNS enrollment is separate from this demo. See headless `ndncert-cloudflare` at `09290ef`, `src/node/ndncert-cloudflare.ts` (DNS orchestration external to NDNCERT), or `agent-new-v2/dns/cloudflare/cloudflare.go` and `framework/ndncert.go`. No DNS token, issuance or node configuration is needed here.
- One unicast route: `/ndn/<domain>/cue/<random-run>`. The producer uses ndnd v1.5.3 `ExecMgmtCmd` for `/localhop/nfd/rib` with client origin 65, a 60 s requested lease and synchronous withdrawal before close. WSS authenticates the management peer. The exchange has a 35 s budget, up to six exact 2 s Interests per case, retrying only Nacks/timeouts. Each case has a distinct name. [policy.cue](demo/policy.cue) is prefixed at runtime; [testbed.lvs](demo/testbed.lvs) checks the full signed Data name with the same ephemeral Ed25519 roles. Rebuild only on schema changes: `pyndntools compile-lvs demo/testbed.lvs -o demo/testbed.lvs.tlv`.

**Live receipt:** keep uncached verbose output showing both endpoints, register 200, all four exact producer replies paired with identical consumer Data (full names and wire SHA-256), both accepts, CUE and LVS rejections, unregister 200 and a non-skipped PASS. A management acknowledgement alone does not show propagation.
