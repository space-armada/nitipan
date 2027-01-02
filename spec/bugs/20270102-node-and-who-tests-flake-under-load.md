# Two tests each failed once when the suite ran under extra load

**Status:** open

Not confirmed. Each failed once, and neither cause is known.

## Observed

On 2027-01-02, a sweep on a 2-CPU Cloud Build machine ran `internal/cli` as 1, 2, and 4 processes beside the other
packages, 12 times each. With 1 process, which is how CI runs it, all 12 runs passed.

- `TestTwoLiveRegistrationsWithOneSessionIDMakeTheAddressAmbiguousAndTheSenderIsBounced` in `internal/node` failed once
  with 2 processes. It failed at `mail_test.go:513`: "calling /v1/mail/send: this broker does not serve it: broker too
  old". The broker in that test is the current one.
- `TestWhoHoldsReadsAV1RecordAndAnUnreadableSidecarAndAQuietNode` in `internal/cli` failed once with 4 processes, after
  6.59 s. Only its node warnings were kept, not the failing assertion. Its `waitFor` calls give up after 5 s of real time.

## Cause

Unknown. The node test sends once, without waiting for the broker to be ready for mail. A later test in the same file
retries its first send. Whether a healthy broker can answer "broker too old" outside a test was not checked.

## Repro

None yet. Run each test alone with a high `-count` and `-cpu=1,2`, and keep the full output.

## Fix

Find the cause first.
