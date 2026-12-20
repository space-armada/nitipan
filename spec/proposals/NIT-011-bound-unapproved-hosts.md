# NIT-011: Bound What an Unapproved Host Can Do to the Broker

**Status:** draft
**Created:** 2026-12-20
**Updated:** 2026-12-20

## Dependencies

- NIT-004
- NIT-006
- NIT-007

## Impacts

- NIT-004 — "Unapproved labels are capped and expire" and "Deleting a forgotten label" remove rows from the seen-label
  table, which NIT-004 only ever adds to. An address whose label was removed then fails with NIT-004's unknown-label error
- NIT-006 — "Plain-HTTP marks" supersedes in part its rule that the marks on keys are never pruned. "Deleting a forgotten
  label" also drops the record of the label's last bound user
- NIT-007 — "Unapproved labels are capped and expire" lets the owner approve a fingerprint before the broker has seen
  its label. "Deleting a forgotten label" bounces mail that a forget keeps for the next approved key

## Summary

Any host that reaches the broker can register, and each new key or machine ID adds permanent records. This proposal
bounds that. Unapproved labels are capped and expire. Marks on keys are pruned without losing track of a key that
crossed plain HTTP. First registrations are rate-limited. The broker owner can delete a forgotten label.

## Motivation

`POST /v1/register` accepts any non-empty bearer key and machine ID. It needs no approval, whether cross-user features
are on or off. Each new machine ID adds a node record, a label row, and a pin record. Each new key adds a mark that
says which scheme it arrived over. Only 8 pending keys are kept for each label, but nothing bounds the rest.

A temporary test registered 200 keys under one machine ID, then 200 new machine IDs. The store grew to 101,725 bytes
with 201 labels.

Every accepted registration clones the whole store, writes it, and syncs it under the broker's one lock. A flood
therefore delays every node. A failed store write, such as one on a full disk, stops the broker.

NIT-006 knew that the marks grow. Its Decision Log keeps them forever, "since a forgotten key's mark must outlive it".
The broker's code comment on the pending-key cap says instead that a host cannot grow the store. That comment is wrong.

The bug is `spec/bugs/20261220-registration-grows-store-without-bound.md`.

## Design Decisions (Settled)

### Unapproved labels are capped and expire

An unapproved label is one with no pinned key, no awaited fingerprint, and no forgotten mark.

- Idle unapproved labels expire
- The number of unapproved labels has a cap. At the cap, a new label evicts the unapproved label that has been idle the
  longest
- A label with an open stream, a lease, or mail is never evicted or expired
- When no label qualifies for eviction, the new registration is refused
- A key whose fingerprint the broker owner approved in advance is always let in, past the cap. The owner can approve a
  fingerprint before the broker has seen its label. A flood then cannot lock out a real machine

Expiry alone was rejected, since the store could still grow without limit inside one expiry window. A cap and expiry
without the advance approval were rejected, since a flood that holds streams open could shut out a real machine.

**Decided by:** user, 2026-12-20

### What expiry and eviction never touch

Expiry and eviction never remove a label that is pinned, awaited, or forgotten. Only a broker-host command removes
authority, as ADR-08 requires. A label removed by expiry or eviction had none.

**Decided by:** user, 2026-12-20

### Last seen means last contact

A label's last-seen time becomes the last time its node contacted the broker. Today only a registration sets it, so a
node that stays connected for weeks looks unseen. Expiry by that time could remove a node in use.

The change also corrects two readers of that time. `nitipan broker bindings` prints it. The broker drops a lapsed lease
once its label has been unseen for 30 days.

**Decided by:** user, 2026-12-20

### Plain-HTTP marks

The node remembers that its key crossed plain HTTP, and the broker prunes its own marks.

- The node records in its state directory that it sent its current key over plain HTTP. It reports that at every
  registration
- The broker keeps marks only for keys that are current, pending, or were once approved
- `nitipan node rekey` makes a new key, which has not crossed plain HTTP

This replaces NIT-006's rule that marks are never pruned. Pruning on the broker alone was rejected. A key exposed over
plain HTTP could then return over HTTPS and look clean, on every node version. Keeping every mark was rejected, since a
host could still grow the store with fresh keys.

**Decided by:** user, 2026-12-20

### Registration rate limit

First registrations are limited for each source address, and all unknown keys together share a global ceiling. A key that
is already registered or approved is exempt, so known machines can reconnect during a flood.

A global limit alone was rejected, since one noisy host could use up the whole allowance. No limit was rejected, since
a host could keep forcing evictions and store writes.

**Decided by:** user, 2026-12-20

### Deleting a forgotten label

A broker-host command deletes a forgotten label. It refuses a label that is not forgotten. One store write bounces the
label's queued mail, ends its leases, drops its delegations, and removes its row. The command prints what it removed. A
machine that registers again after a delete appears as a new unapproved label.

The command runs over the admin socket only, like the other broker-host commands. Refusing while anything names the label
was rejected, since mail queued for a machine that is gone would block the delete.

**Decided by:** user, 2026-12-20

### Version skew

The broker and each node are separate deploy units. Any version of one works with any version of the other.

- **Older node, newer broker:** the node sends no exposure report. The broker reads a missing report as unknown, never as
  clean
- **Newer node, older broker:** the older broker ignores the report, and keeps every mark as it does today

**Decided by:** user, 2026-12-20

## Design Decisions (Open)

### What are the limits, and who sets them?

The design needs a label cap, an expiry period, a per-source rate, and a global rate.

1. Constants in the broker, chosen with room for a large team
2. Fields in the broker config, with defaults

Constraint: the expiry period must be longer than a laptop's usual time offline. An expired label costs a machine only a
fresh registration, but mail and lease addresses that name it stop resolving in between.

### How does the owner approve a fingerprint with no known label, and delete a label?

`nitipan broker approve` takes a label and a fingerprint, and refuses a label the broker has never seen. The node learns
its label only when it registers.

For approval:

1. `nitipan broker approve <fingerprint>`, with the label left out
2. A separate command for an approval in advance

For delete:

1. `nitipan broker delete <label>`, as a new command
2. `nitipan broker forget --delete <label>`, as a flag on the existing one

Constraint: the fingerprint is a 64-bit prefix of the key's hash. An approval with no label pins whichever machine ID
presents a matching key.

### How often is last contact saved?

Every save rewrites the store. Nodes heartbeat every 100 seconds by default.

1. Keep last contact in memory, and save it along with the next store write that happens for another reason
2. Save it at most once per interval for each label, such as once a day
3. Treat a label as in contact while its stream is open, and save the time when the stream closes

Constraint: a broker restart must not make a connected node's label look idle.

### What does an unknown exposure report block?

Turning cross-user features on is refused while a label's current key crossed plain HTTP, or never reported its scheme.
An older node reports its scheme but not its key's history.

1. Unknown keeps today's rule. The scheme the older node reports decides. Leaves undone: an older node's unapproved key
   whose mark was pruned can look clean
2. Unknown blocks turning cross-user features on until the node is upgraded. Leaves undone: nothing, but every older
   node must be upgraded first

### Are pending admissions and unfinished sign-ins capped too?

Both can grow on the sign-in page. A pending admission needs a successful sign-in at the identity provider, and is
stored. An unfinished sign-in needs no login. It is held in memory and expires after 15 minutes.

1. No addition. This proposal covers node registration only
2. Cap both here. This adds scope: the sign-in page's own limits

## Risks

- **A distributed flood delays a new machine's first registration** — likelihood: low, impact: medium.
  A flood from many addresses can use up the global ceiling. Known keys are exempt, so working machines are not
  affected. Mitigation: the owner can approve a new machine's fingerprint in advance.
- **An ingress makes every machine one source** — likelihood: medium, impact: low.
  TLS may end at an ingress in front of the broker, and the broker then sees only the ingress's address. The per-source
  limit acts as a second global limit there. Accepted: it applies only to first registrations.
- **An older node's exposed key looks clean** — likelihood: low, impact: high.
  An older node sends no exposure report. Once the broker prunes its unapproved key's mark, the key can return over HTTPS
  and be approved. Whoever read it on the plain hop could then act as that node. Mitigation: "What does an unknown
  exposure report block?" decides whether such a key blocks cross-user features.
- **Deleting a label cannot be undone** — likelihood: low, impact: medium.
  The delete drops delegations, queued mail, and the last bound user. Mitigation: it works only on a label that was
  already forgotten, and it prints what it removed.
- **An expired label strands stored addresses** — likelihood: medium, impact: low.
  An address that names an expired label fails with the unknown-label error. Accepted: an unapproved label can neither
  send nor receive mail, and the same machine derives the same label when it registers again.

## Milestones

### M1: Cap and expire unapproved labels

**Status:** NOT STARTED

- Registering more new machine IDs than the cap leaves the number of unapproved labels at the cap
- An idle unapproved label expires, and its node, label, and pin records are gone
- A pinned, awaited, or forgotten label survives both expiry and a flood
- A label with an open stream, a lease, or mail survives both expiry and a flood
- A node connected for longer than the expiry period keeps its label, also across a broker restart
- `nitipan broker bindings` shows the time of last contact for a connected node
- A node whose fingerprint was approved in advance registers while the cap is full of labels that cannot be evicted
- The comment on the pending-key cap says what that cap bounds

### M2: Report exposure from the node and prune marks

**Status:** NOT STARTED

- Registering many fresh keys under one machine ID leaves the number of marks bounded
- A key sent over plain HTTP, pruned, and registered again over HTTPS is still reported as exposed
- A rekeyed node reports no exposure
- A once-approved key keeps its mark after a forget
- An older node registers with a newer broker, and a newer node with an older broker
- NIT-006 carries a "Superseded in part by NIT-011; see Decision Log" marker and its log entry

### M3: Rate-limit first registrations

**Status:** NOT STARTED

- A host over its limit is refused, and the refusal causes no store write
- The refusal tells the node to retry, and the node does so on its own
- A registered or approved key reconnects while both limits are used up
- The global ceiling holds against many source addresses

### M4: Delete a forgotten label

**Status:** NOT STARTED

- Deleting a label that is not forgotten is refused, and the error says to forget it first
- A delete bounces queued mail to its senders, ends the label's leases, and drops its delegations in one store write
- The command prints each lease it ended and how much mail and how many delegations it removed
- The same machine registers again as an unapproved, unbound label with no delegation
- No node route and no handoff kind reaches the delete

## Decision Log

- 2026-12-20: Drafted from the bug report. The user chose the cap with expiry and approval in advance, the node-side
  exposure report, the per-source and global rate limits, and the delete that settles what names the label.
- 2026-12-20: The user approved three constraints with the outline. Expiry and eviction never touch a pinned, awaited, or
  forgotten label. Last seen means last contact. A missing exposure report reads as unknown.

## References

- `spec/bugs/20261220-registration-grows-store-without-bound.md`
- ADR-01: the broker never connects to a machine, so a limit only refuses or closes what a node opened
- ADR-05: an identifier is never reassigned. A label is derived from its machine ID and uid, so a deleted one returns
  only for the same pair
- ADR-08: removing authority needs a proof no session can make, so delete is a broker-host command
