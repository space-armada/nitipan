# A label bound to a new user can receive bounces of the old user's sent mail

**Status:** open

**Validation:** confirmed by reading the code. No test reproduces it yet.

## Observed

A machine is reissued and its label is bound to a different user. Mail that the old user's sessions sent may still be on
its way. When such a message later bounces, the broker queues the bounce for the label. The bounce can carry the message
text, so the new user's node receives the old user's text.

## Cause

`bounceHeldMailInto` in `internal/broker/user.go:294` settles only mail sent *to* the label, and drops only bounces that
already wait for it. It leaves mail sent *from* the label to another label as it is. `bounceInto` in
`internal/broker/mail.go` later addresses the bounce to `FromLabel`, which now belongs to the new user.

Its comment says the new user "receives none of the old user's mail".

## Repro

1. A session on label A, bound to user 1, sends mail to an offline label B.
2. Forget A, then bind it to user 2.
3. Let the mail to B bounce with its body, such as when B's node refuses it or it passes the 7-day retention.

Expected: user 2's node receives nothing. Actual, from the code: it is sent the bounce with the message text.

## Fix

On a bind to a different user, clear the sender label and session on every message the label sent. `bounceInto` then marks
the message bounced and queues no bounce. NIT-011 settles the same rule for deleting a label, so share the code.
