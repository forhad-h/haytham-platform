# Platform hardening and supply chain

This is the first slice of Plan 27. It covers the parts that run without a cloud cluster or a signing account:
an in-process range image policy and a report-only supply-chain scan in CI.

## Range image policy

On a real cluster, OPA/Gatekeeper admission policies keep range namespaces from running privileged pods,
mounting host paths or pulling untrusted images. The Haytham scenario format already removes the first two risks
by not giving authors any field for a privileged container or a host mount, so the rule left to enforce is the
**image allow-list**, and Haytham enforces it in process (`internal/policy`) so it holds even in the in-memory
dev mode and before any cluster policy is installed.

### What it checks

For each host image in a scenario:

- **image-allow-list** (deny) — when an allow-list is configured, the image's registry/repository must match one
  of the allowed prefixes. References are normalized first, so `nginx`, `docker.io/library/nginx` and
  `docker.io/library/nginx:1.27` all compare against the same canonical form.
- **image-pinned** (warn) — the image should name a specific tag or a digest; a bare name or `:latest` floats on
  a mutable tag and is flagged, but never blocks.

### Configuring it

```
haytham-orchestrator serve --image-allow ghcr.io/forhad-h/,docker.io/library/
```

or `HAYTHAM_IMAGE_ALLOW=ghcr.io/forhad-h/,docker.io/library/`. With no allow-list (the default, so the shipped
catalogue keeps working), every registry is allowed and only the pinning warning fires.

### Where it runs

- **Run creation** (`POST /v1/runs`) evaluates the resolved scenario and returns `422` with a `policy` array of
  findings if any image is off the allow-list, so an insecure image never reaches the cluster.
- **Authoring validate** (`POST /v1/scenarios/validate`) returns the same findings (denials and warnings) in a
  `policy` field; the visual editor lists them under the validation result.

## Supply-chain scan

CI runs a **report-only** Trivy filesystem scan (`vuln,misconfig,secret`, HIGH/CRITICAL) on every push and PR.
It is `continue-on-error`, so it never blocks a merge; the SARIF report is uploaded as a build artifact. Failing
the build on findings, Grype as a second scanner, and Sigstore signing of images and scenario artifacts are
Plan 27b, alongside the Gatekeeper, Falco and Vault work that needs a real cluster.
