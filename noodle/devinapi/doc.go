// Package devinapi provides a typed, context-aware client for the Devin Cloud
// REST API v3 organization session endpoints used by polling runtimes.
//
// The client performs authentication, JSON encoding, cursor pagination types,
// problem response decoding, and retryability classification. It does not retry
// requests itself; callers control context deadlines and retry policy.
package devinapi
