// TODO: Remove this forwarding file once all callers use go.temporal.io/testx/await.
package await

import (
	"context"
	"testing"
	"time"

	"go.temporal.io/testx/await"
)

type (
	T      = await.T
	Option = await.Option
)

// Poll sets the interval between attempts.
func Poll(interval time.Duration) Option {
	return await.Poll(interval)
}

func Rcv[T any](tb testing.TB, ch <-chan T) T {
	tb.Helper()
	return await.Rcv(tb, ch)
}

func Snd[T any](tb testing.TB, ch chan<- T, value T) {
	tb.Helper()
	await.Snd(tb, ch, value)
}

func Require(ctx context.Context, tb testing.TB, condition func(*T), timeout time.Duration, opts ...Option) {
	tb.Helper()
	await.Require(ctx, tb, condition, timeout, opts...)
}

func Requiref(ctx context.Context, tb testing.TB, condition func(*T), timeout, pollInterval time.Duration, msg string, args ...any) {
	tb.Helper()
	await.Requiref(ctx, tb, condition, timeout, pollInterval, msg, args...)
}

func RequireTrue(tb testing.TB, condition func() bool, timeout time.Duration, opts ...Option) {
	tb.Helper()
	await.RequireTrue(tb, condition, timeout, opts...)
}

func RequireTruef(tb testing.TB, condition func() bool, timeout, pollInterval time.Duration, msg string, args ...any) {
	tb.Helper()
	await.RequireTruef(tb, condition, timeout, pollInterval, msg, args...)
}
