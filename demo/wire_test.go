//go:build integration || testbed

package demo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"

	enc "github.com/named-data/ndnd/std/encoding"
	"github.com/named-data/ndnd/std/ndn"
	"github.com/named-data/ndnd/std/types/optional"
	"github.com/named-data/ndnd/std/utils"
)

// The basic engine serializes handlers. Bound replies as well as Interests.
func serveExact(t *testing.T, producer ndn.Engine, name enc.Name, wire enc.Wire, remaining int, fail func(error)) <-chan struct{} {
	replied := make(chan struct{}, remaining)
	check(t, producer.AttachHandler(name, func(args ndn.InterestHandlerArgs) {
		if remaining > 0 && args.Interest.Name().Equal(name) {
			remaining--
			if err := args.Reply(wire); err != nil {
				fail(err)
				return
			}
			replied <- struct{}{}
		}
	}))
	return replied
}

func roundTrip(t *testing.T, ctx context.Context, producer, consumer ndn.Engine, name enc.Name, wire enc.Wire, attempts int) (ndn.Data, enc.Wire) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	replied := serveExact(t, producer, name, wire, attempts, cancel)
	defer producer.DetachHandler(name)

	var res ndn.ExpressCallbackArgs
	for attempt := 1; ; attempt++ {
		check(t, context.Cause(ctx))
		interest, err := consumer.Spec().MakeInterest(name, &ndn.InterestConfig{
			Nonce: utils.ConvertNonce(consumer.Timer().Nonce()), MustBeFresh: true,
			Lifetime: optional.Some(2 * time.Second),
		}, nil, nil)
		check(t, err)
		result := make(chan ndn.ExpressCallbackArgs, 1)
		check(t, consumer.Express(interest, func(args ndn.ExpressCallbackArgs) { result <- args }))
		select {
		case <-ctx.Done():
			t.Fatal(context.Cause(ctx))
		case res = <-result:
		}
		if res.Result == ndn.InterestResultData {
			break
		}
		if attempt >= attempts || (res.Result != ndn.InterestResultTimeout && res.Result != ndn.InterestResultNack) {
			t.Fatalf("%s: %v nack=%d attempt=%d (%v)", name, res.Result, res.NackReason, attempt, res.Error)
		}
		t.Logf("%s: retry after %v nack=%d", name, res.Result, res.NackReason)
		select {
		case <-ctx.Done():
			t.Fatal(context.Cause(ctx))
		case <-time.After(2 * time.Second): // allow route propagation
		}
	}
	select {
	case <-replied:
	case <-ctx.Done():
		t.Fatalf("%s: no producer reply: %v", name, context.Cause(ctx))
	}
	if !bytes.Equal(res.RawData.Join(), wire.Join()) {
		t.Fatalf("%s: Data wire mismatch", name)
	}
	t.Logf("producer replied, consumer received identical Data %s sha256=%x", name, sha256.Sum256(res.RawData.Join()))
	return res.Data, res.SigCovered
}

func stopEngine(t *testing.T, e ndn.Engine) {
	// Stop signals the engine, which closes its face asynchronously. A face
	// error also calls Stop; don't wait forever on a second stop signal.
	defer e.Face().Close()
	done := make(chan error, 1)
	go func() { done <- e.Stop() }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Second):
		t.Error("engine stop timed out")
	}
}
