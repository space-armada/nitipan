# NIT-012: Run the broker on Kubernetes

**Status:** draft
**Created:** 2026-12-20
**Updated:** 2026-12-20

## Dependencies

- None.

## Impacts

- NIT-004 — "An --insecure flag allows any listen address" adds an exception to its refusal of a public or wildcard
  address without TLS

## Summary

Ship a container image and a Kustomize base that run the nitipan broker on Kubernetes. The broker needs four small
changes: a store volume check that works on Linux, a config file that root may own, an `--insecure` flag that lets it
listen on `0.0.0.0` without TLS, and a health route.

## Motivation

The broker is documented only as a macOS LaunchAgent. There is no Dockerfile and there are no manifests.

A container would not work today either. The broker checks that its store is on a local volume before it opens it. Off
macOS, that check always fails, so the broker never starts.

The CLI and the node are out of scope. They run beside agent sessions.

## Design Decisions (Settled)

### The repo ships a Dockerfile and a Kustomize base

The base holds a StatefulSet, a volume claim, a Service, and the config. A deployment patches in its own host name,
storage class, and ingress.

**Decided by:** user, 2026-12-20

### TLS ends at a separate component

An ingress controller, or something like it, terminates TLS. The broker serves plain HTTP
behind it. The broker already supports this for leases and for one user's own mail.

**Decided by:** user, 2026-12-20

### The Linux volume check allows known local filesystems

The check reads the filesystem type with `statfs`. It allows ext4, XFS, and Btrfs, and refuses everything else. A block
volume such as EBS or GCE Persistent Disk shows up as one of these. NFS, EFS, and CephFS do not. The container's own
overlay filesystem and tmpfs are refused too, since both lose the store with the pod.

**Decided by:** new-proposal, 2026-12-20

### One replica with a persistent volume

The store is one JSON file under an exclusive lock, so only one broker can run. A StatefulSet with one replica stops the
old pod before it starts the new one. Live leases already survive a broker restart.

The claim comes from `volumeClaimTemplates`, so deleting the StatefulSet leaves the store in place. `store` is one
directory below the mount, such as `/data/nitipan/broker.json`. The broker creates that directory itself. It refuses the
root of the volume, which belongs to root. `fsGroup` lets the broker write there.

The base sets `fsGroupChangePolicy: OnRootMismatch`. Without it, Kubernetes can loosen the store directory's mode on a
remount, and the broker refuses a directory open to its group.

**Decided by:** new-proposal, 2026-12-20

### The broker accepts a root-owned config file

The broker refuses a config file that another user owns, and a mounted Secret belongs to root. The broker now accepts
root as an owner too. Root can already read and change anything the broker can, so this gives nothing away. The rule
against group or other write access stays.

The base mounts the config as a single file, so its directory comes from the image and belongs to the broker's user. The
config sets `store` explicitly, because the default path is a macOS one.

**Decided by:** new-proposal, 2026-12-20

### An --insecure flag allows any listen address

The broker refuses a public or wildcard address when it has no certificate. It cannot tell that an ingress terminates
TLS in front of it. `nitipan broker --insecure` skips that refusal and logs a warning at start. Without the flag, the
refusal stays, and its error names the flag.

The base passes `--insecure` and sets `"listen": "0.0.0.0:8443"`. The flag changes only the listen rule. Cross-user
features still refuse to turn on with that listener.

**Decided by:** user, 2026-12-20

### A health route answers 200

`GET /healthz` answers 200 with no authentication and no detail. The pod's probes use it. Some ingresses, such as GKE's
built-in one, send traffic only to a backend that answers an HTTP health check. The broker has no route today that
would pass one.

**Decided by:** new-proposal, 2026-12-20

### Admin commands run through kubectl exec

`kubectl exec` into the pod is access to the broker host. ADR-08's existing rule applies unchanged: no agent session may
have it. The docs say that no agent session may read the kubeconfig that can exec into this pod.

**Decided by:** new-proposal, 2026-12-20

### Cross-user features are unchanged

They stay off behind a plain-HTTP ingress, as they do today. Turning them on takes a certificate on the broker and an
ingress that re-encrypts. This proposal adds nothing for them.

**Decided by:** new-proposal, 2026-12-20

### Cloud Build builds and tests the image

Nothing Linux runs on the development machine. Cloud Build builds the image and starts the broker in it.

The image has a numeric user with a passwd entry. Kubernetes cannot tell that a named user is not root, and the broker
finds its config through the user database.

**Decided by:** new-proposal, 2026-12-20

## Design Decisions (Open)

### Where is the image published?

- Artifact Registry, pushed by the Cloud Build trigger that already runs on main. Recommended, since CI is already there
- GitHub Container Registry, which needs a push credential in Cloud Build

Either way, a pull request build never publishes, and the cluster needs read access to the registry.

## Risks

- **A public ingress exposes open registration** — likelihood: low, impact: medium. An unapproved host can grow the store
  without bound. See `spec/bugs/20261220-registration-grows-store-without-bound.md`.
  Mitigation: the docs say to keep the ingress on a private network until NIT-011 fixes it.
- **Someone passes `--insecure` with no TLS in front** — likelihood: low, impact: medium. Node credentials then cross
  the network in the clear.
  Mitigation: the flag is off by default, its name says what it does, and the broker logs a warning at start.

## Milestones

### M1: Broker changes

**Status:** NOT STARTED

- The broker opens a store on ext4, XFS, or Btrfs on Linux
- The broker refuses a store on NFS, CephFS, overlay, tmpfs, or an unknown type, and the error names the type
- The macOS check behaves as before
- `make ci` and Cloud Build pass, including on a container whose temp directory is an overlay filesystem
- The broker loads a config file that root owns, and still refuses one that a third user owns
- With `--insecure`, the broker starts on `0.0.0.0` without TLS and logs a warning
- Without it, the broker still refuses that address, and the error names the flag
- Cross-user features still refuse to turn on there
- `GET /healthz` answers 200 without a key

### M2: Container image

**Status:** NOT STARTED

- Cloud Build builds the image, and the broker in it runs as a non-root numeric user
- In Cloud Build, the broker starts in the image with its store on a mounted volume, answers `/healthz`, and exits cleanly on `SIGTERM`
- A build on main publishes the image, and a pull request build does not

### M3: Kustomize base and docs

**Status:** NOT STARTED

- The base renders with `kustomize build`
- On the user's cluster, a node registers through the ingress, and `nitipan broker approve` works through `kubectl exec`
- On the user's cluster, a lease survives deleting the pod
- On the user's cluster, a node's stream stays connected through the ingress, or the docs name the timeout to raise
- `docs/operations/` covers deploying, upgrading, and backing up the broker on Kubernetes. That includes rolling
  back an image that never became ready, which takes deleting the stuck pod

## Decision Log

- 2026-12-20: Drafted. The user chose the broker as the only scope, TLS at a separate component, and a Dockerfile with a
  Kustomize base.
- 2026-12-20: (new-proposal) The remaining settled decisions were chosen while drafting, without asking. Each took the
  option that changes the broker least.
- 2026-12-20: (new-proposal) Dropped an init container that copied the config, changed its owner, and filled in the pod's
  IP. The user questioned its complexity. Two small broker changes replace it.
- 2026-12-20: (new-proposal) Dropped the `--listen` flag that carried the pod's IP. The user rejected it. The broker warns
  about a public or wildcard address without TLS instead of refusing it.
- 2026-12-20: The user chose an `--insecure` flag over a warning for everyone. The refusal stays the default.
- 2026-12-20: (new-proposal, addition) A critique pass found no defect in the overall design. `GET /healthz` replaces TCP
  probes, since some ingresses need an HTTP health check. The store path, the claim, the user ID, and the kubeconfig
  rule are now stated.

## References

- NIT-011: bounds what an unapproved host can do to the broker
- ADR-01: nodes dial out, so only the broker's address must be reachable
- ADR-08: broker authority needs a proof no session can make
- NIT-004: the broker, its store, and its listen rules
- NIT-006: the listener rule for cross-user features
