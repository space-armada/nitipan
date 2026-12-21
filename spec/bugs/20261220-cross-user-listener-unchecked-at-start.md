# Cross-user features stay on when the broker moves to a plain-HTTP listener

**Status:** open

## Observed

Cross-user features need the broker's own listener on loopback, or serving TLS itself. The broker checks that only when
the owner turns the features on. A store that already has them on keeps them on when the broker restarts with no
certificate on a private address.

This is traced through the code. It is not reproduced.

## Cause

`SetCrossUserEnabled` in `internal/broker/user.go:462` holds the only check. `runBroker` in `internal/cli/node.go` checks
the listen address with `CheckListen`, which allows plain HTTP on a private address and does not read the store.

## Repro

1. Run a broker with a certificate and an `oidc` block. Turn cross-user features on.
2. Remove `cert_file` and `key_file`, set `listen` to a private address, and restart.

Expected: the broker refuses, or cross-user features are off. By the trace, it starts with them on.

## Fix

This is a design call:

- Refuse to start, with an error that names both ways out. Nothing crosses the network in the clear, but the owner's own
  leases stop too
- Start with cross-user features inactive until the listener qualifies, and log a warning

NIT-012 decides it: the broker refuses to start. Suspending the features would let other users' nodes send their keys
over the plain hop before the broker refused them. NIT-012 M1 builds it.
