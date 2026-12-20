# NIT-012: Run the broker on Kubernetes

**Status:** draft
**Created:** 2026-12-20
**Updated:** 2026-12-20

## Dependencies

- None.

## Impacts

- None.

## Summary

Ship a container image and a Kustomize base that run the nitipan broker on Kubernetes. The broker needs one code change:
a store volume check that works on Linux.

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

An ingress controller, or something like it, terminates TLS. The broker serves plain HTTP on the pod's private address.
The broker already supports this for leases and for one user's own mail.

**Decided by:** user, 2026-12-20

### The Linux volume check allows known local filesystems

The check reads the filesystem type with `statfs`. It allows ext4, XFS, and Btrfs, and refuses everything else. A block
volume such as EBS or GCE Persistent Disk shows up as one of these. NFS, EFS, and CephFS do not. The container's own
overlay filesystem and tmpfs are refused too, since both lose the store with the pod.

**Decided by:** new-proposal, 2026-12-20

### One replica with a persistent volume

The store is one JSON file under an exclusive lock, so only one broker can run. A StatefulSet with one replica stops the
old pod before it starts the new one. Live leases already survive a broker restart.

**Decided by:** new-proposal, 2026-12-20

### An init container prepares the config

The broker refuses a config file that another user owns, and a mounted Secret belongs to root. It also refuses to listen
on `0.0.0.0` without TLS. The init container solves both with no broker change. It copies the config from the Secret to
a directory the broker's user owns, and fills in the pod's IP as the listen address. It also sets the store directory
back to mode 0700, since Kubernetes can loosen it when it mounts the volume.

The config sets `store` explicitly, because the default path is a macOS one.

**Decided by:** new-proposal, 2026-12-20

### Probes use the TCP port

The broker exits when a store write fails, so a process that still listens is a good enough signal. No health endpoint is
added.

**Decided by:** new-proposal, 2026-12-20

### Admin commands run through kubectl exec

`kubectl exec` into the pod is access to the broker host. ADR-08's existing rule applies unchanged: no agent session may
have it. The docs say so in one sentence.

**Decided by:** new-proposal, 2026-12-20

### Cross-user features are unchanged

They stay off behind a plain-HTTP ingress, as they do today. Turning them on takes a certificate on the broker and an
ingress that re-encrypts. This proposal adds nothing for them.

**Decided by:** new-proposal, 2026-12-20

### Cloud Build builds and tests the image

Nothing Linux runs on the development machine. Cloud Build builds the image and starts the broker in it.

**Decided by:** new-proposal, 2026-12-20

## Design Decisions (Open)

### Where is the image published?

- Artifact Registry, pushed by the Cloud Build trigger that already runs on main. Recommended, since CI is already there
- GitHub Container Registry, which needs a push credential in Cloud Build

## Risks

- **A public ingress exposes open registration** — likelihood: low, impact: medium. An unapproved host can grow the store
  without bound. See `spec/bugs/20261220-registration-grows-store-without-bound.md`.
  Mitigation: the docs say to keep the ingress on a private network until NIT-011 fixes it.
- **The pod's address is not in a private range** — likelihood: low, impact: medium. Some clusters use `100.64.0.0/10`,
  which the broker treats as public.
  Mitigation: the broker refuses to start and names the address. Giving it a certificate lifts the limit.

## Milestones

### M1: Linux volume check

**Status:** NOT STARTED

- The broker opens a store on ext4, XFS, or Btrfs on Linux
- The broker refuses a store on NFS, CephFS, overlay, tmpfs, or an unknown type, and the error names the type
- The macOS check behaves as before

### M2: Container image

**Status:** NOT STARTED

- Cloud Build builds the image, and the broker in it runs as a non-root user
- In Cloud Build, the broker starts in the image, accepts a TCP connection, and exits cleanly on `SIGTERM`
- A build on main publishes the image

### M3: Kustomize base and docs

**Status:** NOT STARTED

- The base renders with `kustomize build`
- On the user's cluster, a node registers through the ingress, and `nitipan broker approve` works through `kubectl exec`
- On the user's cluster, a lease survives deleting the pod
- `docs/operations/` covers deploying, upgrading, and backing up the broker on Kubernetes

## Decision Log

- 2026-12-20: Drafted. The user chose the broker as the only scope, TLS at a separate component, and a Dockerfile with a
  Kustomize base.
- 2026-12-20: (new-proposal) The remaining settled decisions were chosen while drafting, without asking. Each takes the
  option that changes the broker least.

## References

- NIT-011: bounds what an unapproved host can do to the broker
- ADR-01: nodes dial out, so only the broker's address must be reachable
- ADR-08: broker authority needs a proof no session can make
- NIT-004: the broker, its store, and its listen rules
- NIT-006: the listener rule for cross-user features
