# A repeat sign-in by a pending person rewrites the whole store

**Status:** open

## Observed

A person who is waiting for admission and signs in again makes the broker write and sync its whole store. Nothing in it
changes. Anyone with an account at the configured identity provider can repeat this to slow every node.

## Cause

`RecordPendingAdmission` in `internal/broker/user.go:116` returns early only for an admitted person. For someone already
pending, it still calls `b.commit`. The commit checks for the record inside its function and adds nothing. `commit`
clones, writes, and syncs the store whatever the function did.

## Repro

Traced from the code during a review of NIT-011 on 2026-12-21. Not run.

1. Configure OIDC, and sign in on the sign-in page as a person who is not admitted.
2. Sign in again as the same person.

Expected: the second sign-in writes nothing. Actual: it rewrites the store.

## Fix

Return before the commit when the pending record already exists. NIT-011's "The sign-in page is bounded too" includes
this fix, in its M5.
