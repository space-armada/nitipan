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
- NIT-006 — "Deleting a forgotten label" drops the record of the label's last bound user, which NIT-006 uses to notice a
  new user. "Admission past the cap" keeps its pairing flow working while the cap is full
- NIT-007 — "Unapproved labels are capped and expire" lets the owner approve a fingerprint before the broker has seen
  its label. "Deleting a forgotten label" bounces mail that a forget keeps for the next approved key
- NIT-012 — its ingress gives every node one source address. See "How does the broker find a node's source address
  behind an ingress?"

## Summary

Any host that reaches the broker can register, and each new key or machine ID adds permanent records. This proposal
bounds that. Unapproved labels are capped and expire, and the fields a node reports have size limits. Registrations from
unapproved keys are rate-limited. The broker owner can delete a forgotten label. Marks on keys are still kept forever, so
the rate limit slows their growth and does not stop it.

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
- A label with an open stream or a live lease is never evicted or expired. A lapsed lease and an end fact do not protect
  a label. They go with it
- When no label qualifies for eviction, the new registration is refused
- A key whose fingerprint the broker owner approved in advance is always let in, past the cap. The owner can approve a
  fingerprint before the broker has seen its label

Expiry alone was rejected, since the store could still grow without limit inside one expiry window. A cap and expiry
without the advance approval were rejected, since a flood that holds streams open could shut out a real machine. Letting
any lease protect a label was rejected. A host could claim one lease for each label, disconnect, and hold the cap for 30
days.

**Decided by:** user, 2026-12-20

### Admission past the cap

The broker owner can admit a fingerprint past the cap without approving it. The label stays unapproved and unbound, so a
coworker can still pair it to themselves. Advance approval alone does not serve a coworker, since it binds the label to
the broker owner.

**Decided by:** user, 2026-12-20

### Field size limits

The broker limits the length of the machine ID, host, and user in a registration, and of the pairing hash. Today only
the 8 MiB request limit applies. One registration with a 7 MiB host name grew a test store from 765 bytes to 7.3 MB, so
a cap on labels alone does not bound the store.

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

### Plain-HTTP marks are never pruned

NIT-006's rule stands. The broker keeps the mark of every key, so a key that once crossed plain HTTP always blocks
cross-user features. The rate limit slows how fast a host can add marks.

Pruning was rejected. Someone who read an exposed key could push it out of the pending list with fresh keys, let its
mark be pruned, and register it again over HTTPS. The key would look clean, and the owner would approve it, since its
fingerprint is the real machine's. A report from the node does not prevent that, since whoever holds the key sends the
report. A node upgraded from an older version also cannot know its key's history.

**Decided by:** user, 2026-12-20

### Registration rate limit

- A key the broker has not registered is limited for each source address, and all such keys together share a global
  ceiling
- A registered key that is not approved has a limit of its own, for that key
- An approved key, and a key approved in advance, is exempt
- A registration that changes nothing stored causes no store write

A global limit alone was rejected, since one noisy host could use up the whole allowance. No limit was rejected, since
a host could keep forcing evictions and store writes. Exempting every registered key was rejected. A host could register
one key, then repeat that registration to force a store write each time.

**Decided by:** user, 2026-12-20

### Deleting a forgotten label

A broker-host command deletes a forgotten label. It refuses a label that is not forgotten. One store write does all of
this:

- Bounces the label's queued mail
- Detaches the label from mail it sent, and drops bounces waiting for it. Recipients still get mail already on its way,
  and no bounce returns for it
- Ends its leases and drops its delegations
- Removes its row

The command prints what it removed. A machine that registers again after a delete appears as a new unapproved label.

The command runs over the admin socket only, like the other broker-host commands. Refusing while anything names the label
was rejected, since mail queued for a machine that is gone would block the delete. Leaving sent mail alone was rejected.
The delete drops the label's last bound user, so a reissued machine could receive its previous user's bounced text.

**Decided by:** user, 2026-12-20

### Version skew

The broker and each node are separate deploy units. This proposal changes no message between them.

- **Older node, newer broker:** a refused registration is an ordinary error. The node warns and retries with backoff, as
  it does today
- **Newer node, older broker:** nothing changes
- **Broker rolled back to an older version:** admissions and advance approvals with no label are new optional fields in
  the store. The older broker drops them on its next write, and the owner repeats them after the next upgrade

**Decided by:** new-proposal, 2026-12-20

## Design Decisions (Open)

### What are the limits, and who sets them?

The design needs a label cap, an expiry period, field sizes, and three rates: per source, global, and per registered key.

1. Constants in the broker, chosen with room for a large team
2. Fields in the broker config, with defaults

Constraints:

- The expiry period must be longer than a laptop's usual time offline. An expired label costs a machine only a fresh
  registration, but lease addresses that name it stop resolving in between
- The per-key rate must let a node reconnect after its usual backoff, which starts at one second and reaches 30 seconds

### What are the new broker-host commands?

`nitipan broker approve` takes a label and a fingerprint, and refuses a label the broker has never seen. The node learns
its label only when it registers.

For approving and admitting a fingerprint with no label:

1. `nitipan broker approve <fingerprint>` with the label left out, and a new command that admits without approving
2. One new command that only admits past the cap. The owner then approves the label as today. Changes the settled advance
   approval into two steps

For delete:

1. `nitipan broker delete <label>`, as a new command
2. `nitipan broker forget --delete <label>`, as a flag on the existing one

Constraints:

- `nitipan broker admit` already exists, and admits a person
- The fingerprint is a 64-bit prefix of the key's hash. An approval with no label pins whichever machine ID presents a
  matching key
- `nitipan broker pending` walks known labels only, and `forget` takes a label. An approval or admission with no label
  needs a way to be listed and withdrawn. Otherwise a mistyped one stands unseen

### How often is last contact saved?

Every save rewrites the store. Nodes heartbeat every 100 seconds by default.

1. Keep last contact in memory, and save it along with the next store write that happens for another reason. Leaves
   undone: a crash loses the time
2. Save it at most once per interval for each label, such as once a day
3. Treat a label as in contact while its stream is open, and save the time when the stream closes. Leaves undone: a crash
   loses the time
4. An open stream counts as contact, the time is saved at most once per interval, and nothing expires or is evicted for a
   grace period after the broker starts

Constraints:

- A broker restart must not make a connected node's label look idle
- The first start after the upgrade reads times that only registrations set, so they can be weeks old for a connected node

### How does the broker find a node's source address behind an ingress?

NIT-012 puts an ingress in front of the broker. Every node then has the ingress's address, so one noisy host can use up
the per-source limit for every new machine.

1. No change. The per-source limit acts as a second global limit there, and the owner approves or admits new machines in
   advance. Leaves undone: the noisy-host case the per-source limit exists for
2. Read the client address from a header, only when the connection comes from a proxy named in the broker config. This
   adds scope: a config field and a trust rule

### Are the broker's other unapproved writes limited too?

With cross-user features off, an unapproved node can also claim leases and report mail. `POST /v1/pair` takes an
unapproved key at any time. Each call can write the store.

1. No addition. Registration is limited, and the risk below stays
2. Apply the per-key limit to every call an unapproved key makes. This adds scope: calls other than registration

### Are pending admissions and unfinished sign-ins capped too?

Both can grow on the sign-in page. A pending admission needs a successful sign-in at the identity provider, and is
stored. An unfinished sign-in needs no login. It is held in memory and expires after 15 minutes.

1. No addition. This proposal covers node registration only
2. Cap both here. This adds scope: the sign-in page's own limits

## Risks

- **Marks on keys still grow** — likelihood: low, impact: medium.
  Each new key adds a mark of about 80 bytes that nothing removes. A flood that lasts for months still grows the store.
  Accepted by the user: a hard limit would need pruning, and pruning lets an exposed key look clean.
- **A distributed flood delays a new machine's first registration** — likelihood: low, impact: medium.
  A flood from many addresses can use up the global ceiling. Mitigation: approved machines are exempt, and the owner can
  approve or admit a new machine's fingerprint in advance.
- **An ingress makes every machine one source** — likelihood: high once NIT-012 ships, impact: medium.
  One noisy host then delays every new machine. Mitigation: the owner can approve or admit a fingerprint in advance. "How
  does the broker find a node's source address behind an ingress?" decides whether to do more.
- **An unapproved node can still force store writes** — likelihood: low, impact: medium.
  Claims, mail reports, and pairing each write the store. "Are the broker's other unapproved writes limited too?" decides
  whether to limit them.
- **Deleting a label cannot be undone** — likelihood: low, impact: medium.
  The delete drops delegations, queued mail, and the last bound user. Mitigation: it works only on a label that was
  already forgotten, and it prints what it removed.
- **An expired label strands stored addresses** — likelihood: medium, impact: low.
  An address that names an expired label fails with the unknown-label error. Accepted: an unapproved label can neither
  send nor receive mail, and the same machine derives the same label when it registers again.
- **Another host takes a removed label** — likelihood: low, impact: low.
  A label carries about 44 bits, and only its stored row detects a collision. Once the row is gone, a host could search
  for a machine ID that derives the same label. The real machine is then refused. Accepted: the search costs about 2^44
  hashes, the new label is unapproved, and the owner recovers with a forget and a delete.

## Milestones

### M1: Cap and expire unapproved labels

**Status:** NOT STARTED

- Registering more new machine IDs than the cap leaves the number of unapproved labels at the cap
- A registration or pairing whose field is over its size limit is refused, with no store write
- An idle unapproved label expires, and its node, label, pin, pairing code, and lapsed lease records are gone
- An eviction also drops the label's in-memory state, and a refused registration leaves none
- A pinned, awaited, or forgotten label survives both expiry and a flood
- A label with an open stream or a live lease survives both expiry and a flood. One with only a lapsed lease does not
- A node connected for longer than the expiry period keeps its label, also across a broker restart and the first start
  after the upgrade
- `nitipan broker bindings` shows the time of last contact for a connected node
- While the cap is full of labels that cannot be evicted, a node approved in advance registers, and a coworker pairs a
  node that was only admitted
- The refusal at the cap says how to approve or admit the node
- The comment on the pending-key cap says what that cap bounds

### M2: Rate-limit registrations

**Status:** NOT STARTED

- A host over its limit is refused, and the refusal causes no store write
- Repeating one registered, unapproved key with a new host name each time is held to the per-key limit
- A registration that changes nothing stored causes no store write
- An approved key reconnects while every limit is used up
- The global ceiling holds against many source addresses
- The table of sources is bounded, and IPv6 addresses count by prefix

### M3: Delete a forgotten label

**Status:** NOT STARTED

- Deleting a label that is not forgotten is refused, and the error says to forget it first
- A delete bounces queued mail to its senders, ends the label's leases, and drops its delegations in one store write
- Mail the label sent is still delivered after a delete. When it later fails, no bounce is queued for the label
- A delete also removes the label's sessions, binding, pairing code, node record, pin, and lease rows, and closes any open
  stream
- The command prints each lease it ended, how much mail and how many delegations it removed, and any awaited approval it
  discarded
- The same machine registers again as an unapproved, unbound label with no delegation
- No node route and no handoff kind reaches the delete
- NIT-004 and NIT-007 carry "Superseded in part by NIT-011; see Decision Log" markers and their log entries

## Decision Log

- 2026-12-20: Drafted from the bug report. The user chose the cap with expiry and approval in advance, the node-side
  exposure report, the per-source and global rate limits, and the delete that settles what names the label.
- 2026-12-20: The user approved three constraints with the outline. Expiry and eviction never touch a pinned, awaited, or
  forgotten label. Last seen means last contact. A missing exposure report reads as unknown.
- 2026-12-20: A design critique found that some reasons behind the user's choices were false, so the user was asked again.
  - Marks on keys are never pruned. The earlier choice had the node report its key's exposure and the broker prune. A key
    read on a plain hop could still be made to look clean. The exposure report, its milestone, and its skew rules went
    with it.
  - Only approved keys are exempt from the rate limit. The earlier choice exempted every registered key.
  - Only a live lease protects an unapproved label. The earlier choice said any lease or mail. An unapproved label can
    neither send nor receive mail, so the mail rule is gone.
- 2026-12-20 (addition): The user added field size limits and admission past the cap without approval.
- 2026-12-20: The user extended the delete to mail the label sent.
- 2026-12-20 (new-proposal): The skew behavior follows from keeping the wire format unchanged.

## References

- `spec/bugs/20261220-registration-grows-store-without-bound.md`
- ADR-01: the broker never connects to a machine, so a limit only refuses or closes what a node opened
- ADR-05: an identifier is never reassigned. "Another host takes a removed label" covers the collision that a removed row
  no longer detects
- ADR-08: removing authority needs a proof no session can make, so delete is a broker-host command
