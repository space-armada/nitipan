# NIT-012: Run the broker on Kubernetes

**Status:** designing
**Created:** 2026-12-20
**Updated:** 2026-12-21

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

This proposal adds nothing for them. Turning them on still takes a certificate on the broker and an ingress that
re-encrypts.

A store that is moved keeps its behavior. Moving the whole store is how a user keeps what they had, so the broker
behaves with it as it did before, cross-user setting included.

**Decided by:** user, 2026-12-21

### Cloud Build builds and tests the image

Nothing Linux runs on the development machine. Cloud Build builds the image and starts the broker in it.

The image has a numeric user with a passwd entry. Kubernetes cannot tell that a named user is not root, and the broker
finds its config through the user database.

**Decided by:** new-proposal, 2026-12-20

### The image is published to Artifact Registry under immutable commit tags

Where is the image published?

- Artifact Registry, pushed by the Cloud Build trigger that already runs on main. Recommended, since CI is already there
- GitHub Container Registry, which needs a push credential in Cloud Build

Either way, a pull request build never publishes, and the cluster needs read access to the registry.

Chosen: Artifact Registry, pushed by the `nitipan-main` trigger with the build's own service account. No long-lived key
exists on either side of the push.

The build runs once. The image the build starts and tests is the image it pushes, by digest. Each image is tagged with
its commit, and the repository refuses to move a tag. There is no `latest` or `main` tag. A mutable tag would let a
rescheduled pod pull a newer broker with no operator action. A newer broker rewrites the store at a version the old one
refuses, so the rollback that M3 documents would need a store backup and lose every write since.

The binary in the image reports the same commit as its version. The build passes it in, since the build may have no git
history to describe.

The pull request trigger runs as a service account that cannot write to the repository. A pull request can edit
`cloudbuild.yaml`, so a branch condition in the file cannot keep it from publishing. Only the account's access can.

The base names a neutral image. Each deployment sets the registry path and the digest with Kustomize `images:`. The
committed base then names no Google Cloud project. The digest comes from the main build's own record, not from a lookup
by tag. Anyone who could publish to the repository could claim a commit's tag before the main build does, and the
repository would then refuse the main build's push.

Rejected: GitHub Container Registry from Cloud Build needs a long-lived GitHub token with package write access in Secret
Manager. A pull request build could read it, unless the triggers' accounts are split anyway. GitHub Container Registry
from GitHub Actions publishes a second build that the Cloud Build start test never ran. Publishing nothing leaves every
upgrade to a manual build and push, and leaves no image history for a rollback. Publishing only on release tags is
equally sound, but the repo has no tags or release process, and M2 publishes from main.

**Decided by:** proposal-reviewer (autonomous), 2026-12-21

### The image repository is never public

The cluster's pull identity gets the reader role on the repository. Nobody else can pull the image.

**Decided by:** user, 2026-12-21

## Design Decisions (Open)

None.

## Risks

- **A public ingress exposes open registration** — likelihood: low, impact: medium. An unapproved host can grow the store
  without bound. See `spec/bugs/20261220-registration-grows-store-without-bound.md`.
  Mitigation: the docs say to keep the ingress on a private network until NIT-011 fixes it.
- **Someone passes `--insecure` with no TLS in front** — likelihood: low, impact: medium. Node credentials then cross
  the network in the clear.
  Mitigation: the flag is off by default, its name says what it does, and the broker logs a warning at start.
- **Any pod in the cluster reaches the broker over plain HTTP** — likelihood: low, impact: medium. The Service listens
  on every pod address without TLS, so a pod in another namespace reaches open registration and node traffic past any
  ingress allowlist.
  Mitigation: the docs say to admit only the ingress controller to the broker's pods with a NetworkPolicy.
- **The registration mitigation leans on NIT-011, which is still in design** — likelihood: medium, impact: low.
  NIT-011 adds a `trusted_proxies` broker setting so that its rate limits see each node's address behind an ingress.
  Without it, every node behind this ingress shares one allowance. NIT-011's design can still shift.
  Accepted: the docs' advice to keep the ingress on a private network stands on its own, whatever NIT-011 decides.
  The M3 docs name the ingress in `trusted_proxies` once the broker has that setting.
- **An upgrade cannot be rolled back without a backup** — likelihood: medium, impact: medium. A newer broker stamps the
  store with its own version as it opens it, and an older broker refuses that store. This is a one-way door on every
  upgrade that changes the store's version.
  Mitigation: deployments pin a digest, so no reschedule upgrades the broker by itself. The upgrade docs take a backup
  before each upgrade, and M3 checks a restore on the user's cluster.

## Milestones

### M1: Broker changes

**Status:** NOT STARTED

- The broker opens a store on ext4, XFS, or Btrfs on Linux
- The broker refuses a store on NFS, CephFS, overlay, tmpfs, or an unknown type, and the error names the type
- The macOS check behaves as before
- `make ci` and Cloud Build pass, including on a container whose temp directory is an overlay filesystem
- The broker loads a config file that root owns, and still refuses one that a third user owns
- The node's config rules are unchanged: it still refuses a config file that root owns
- With `--insecure`, the broker starts on `0.0.0.0` without TLS and logs a warning
- Without it, the broker still refuses that address, and the error names the flag
- Cross-user features still refuse to turn on there
- `GET /healthz` answers 200 without a key

### M2: Container image

**Status:** NOT STARTED

- Cloud Build builds the image, and the broker in it runs as a non-root numeric user
- In Cloud Build, the broker starts in the image with its store on a mounted volume, answers `/healthz`, and exits
  cleanly on `SIGTERM`. That volume reports ext4, XFS, or Btrfs
- A build on main publishes the image, and a pull request build does not
- The published image carries its commit as its tag, and its digest is the digest the build tested
- Pushing a second image under an existing tag fails
- `nitipan --version` in the image prints the commit
- The pull request trigger's service account has no write access to the repository. The user confirms it with
  `gcloud builds triggers describe` on both triggers
- The pull request trigger's service account has no write role on the Artifact Registry repository, by the
  repository's and the project's IAM policies
- The build records the digest it pushed where a deployment can read it. Only the main trigger's account can write
  that record
- The documented digest lookup reads only builds of the main trigger on main

### M3: Kustomize base and docs

**Status:** NOT STARTED

- The base renders with `kustomize build`, and names no registry path, project, or mutable tag
- The base's `runAsUser` and `fsGroup` match the uid and gid of the image's passwd entry
- The docs say how a deployment sets its image by the digest from the main build's record, and how its cluster's pull
  identity gets the reader role
- A moved store behaves in the cluster as it did before
- On the user's cluster, a node registers through the ingress, and `nitipan broker approve` works through `kubectl exec`
- On the user's cluster, a lease survives deleting the pod
- On the user's cluster, a node's stream stays connected through the ingress, or the docs name the timeout to raise
- `docs/operations/` covers deploying, upgrading, and backing up the broker on Kubernetes. That includes rolling
  back an image that never became ready, which takes deleting the stuck pod
- The upgrade docs take a backup of the store before each upgrade. A newer broker can rewrite the store at a version
  the older one refuses, so a rollback past that point restores the backup
- On the user's cluster, a store restored from a backup into the claim, with the StatefulSet scaled to zero, opens in
  the next pod
- The docs say how to recover when the broker refuses a store directory that is open to its group
- The NetworkPolicy docs say the policy takes effect only on a cluster that enforces NetworkPolicy
- When the broker has NIT-011's `trusted_proxies` setting, the Kubernetes docs set it to the ingress controller's
  address range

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
- 2026-12-20: Review start: 3 milestones, 10 settled decisions, 2 risks, no `**Live after:**` lines or row gates; out
  of scope: the CLI and the node, and any change to cross-user features. The user asked for an autonomous review of the
  open question on where the image is published. Baseline commit: "spec: fix the Kubernetes broker proposal after a
  critique pass".
- 2026-12-21: (autonomous, addition) The image goes to Artifact Registry, pushed by the main trigger, under immutable
  commit tags. The tested digest is the pushed digest, the pull request trigger's account cannot write, and the base
  names a neutral image. Converged in 1 pass. The addition is public read on the repository for a cluster outside the
  project, which lets anyone pull the image.
- 2026-12-21: (autonomous) Reopened "Admin commands run through kubectl exec". Its rule named only the kubeconfig. A GKE
  kubeconfig holds no secret, and a new pod that mounts the claim, or a write to the config Secret, gives the same
  authority as exec. The rule now names every route to running code as the broker's uid, and M2 checks the pull request
  trigger's account against them. Converged in 1 pass.
- 2026-12-21: (autonomous, addition) Reopened "Cross-user features are unchanged", which was false for a store moved
  with the features on. The broker refuses to start in that case, and marks a key by its own listener. This narrows the
  statement that the proposal adds nothing for cross-user features. It brings in a start-time check and a change to how
  key schemes are recorded, and fixes two open bugs. Converged in 1 pass.
- 2026-12-21: (autonomous) Re-check: the broker-host rule stopped at the broker's namespace, but a privileged or
  hostPath pod in any namespace, or `nodes/proxy`, reaches the claim. The rule now treats the whole cluster as the
  broker host and lists routes as examples. M2's check covers the pull request account cluster-wide, and its Artifact
  Registry write role.
- 2026-12-21: (autonomous, addition) Third pass: publishing to the image repository is a route too, since an image
  pushed under a commit's tag first is the one a deployment by tag would run. The rule is lifted to any power over the
  broker's code, config, or storage, wherever granted. Deployments pin the digest from the main build's record. The
  addition is the requirement that agents needing cloud access get a separate project. A closing re-check follows.
- 2026-12-21: (autonomous) Closing re-check converged. It routed two M2 checks on who writes the digest record and
  which builds the lookup reads.
- 2026-12-21: (autonomous) Risk review added three risks: an upgrade cannot be rolled back without a backup (mitigated),
  the operator's own cloud credentials are a broker-host route (mitigated in the docs; no code enforces it), and anyone
  can pull the image (accepted). No risk is rated high likelihood and high impact.
- 2026-12-21: (autonomous) Growth stop: the rule that cross-user features never run behind a plain hop added a start
  refusal and key marking, and the next pass found that the refusal needs a way out that does not exist yet. No more
  cases were added for it. The question goes to the review gate. Dropped a finding about an empty `listen`, since the
  config loader refuses a config with none.
- 2026-12-21: Review gate: the user kept "Cross-user features are unchanged" and ruled that a moved store keeps its
  behavior, so the start refusal and key marking are withdrawn. The user ruled the image repository is never public.
  The user rejected the separate-project requirement, and the broker-host rule returns to its drafted text. The checks
  and the risk built on those were withdrawn.
- 2026-12-21: (autonomous) Coherence review routed checks to M1 (the node's config rule), M2 (the start test's volume
  type), and M3 (passwd uid, backups before upgrade, restore, group-mode recovery, `trusted_proxies`). Added two risks.
  Dropped a finding that NIT-004 does not record `--insecure`, since NIT-004 is implemented and frozen and the Impacts
  entry records it.

## References

- NIT-011: bounds what an unapproved host can do to the broker
- ADR-01: nodes dial out, so only the broker's address must be reachable
- ADR-08: broker authority needs a proof no session can make
- NIT-004: the broker, its store, and its listen rules
- NIT-006: the listener rule for cross-user features
