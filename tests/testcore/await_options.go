package testcore

import "go.temporal.io/server/common/testing/await"

// AwaitESToSettle is the await timeout for Elasticsearch shards to become consistent.
var AwaitESToSettle = await.Timeout(WaitForESToSettle)
