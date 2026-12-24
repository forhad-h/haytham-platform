# Scenario versioning and export (Plan 24)

Every scenario in the catalogue carries a **version** and can be exported as a file, so an instructor can
tell two scenarios apart, track when one changed, and hand it off.

## Version

A scenario's version is the SHA-256 digest (first 12 hex chars) of its **canonical YAML**
(`sigs.k8s.io/yaml` marshal of the parsed scenario). Identical content always yields the same version,
and any edit — a new host, a changed objective, a different flag digest — changes it. It is not a
sequence number; it identifies content.

## API

| Endpoint | Purpose |
|---|---|
| `GET /v1/scenarios` | list, each with its `version` |
| `GET /v1/scenarios/{slug}` | full scenario: objectives, flags (digests), links, networks, `version` and canonical `yaml` |
| `GET /v1/scenarios/{slug}/export` | the canonical `scenario.yaml` as a download |

The instructor dashboard shows each scenario's version as a badge and an **Export** button that downloads
its YAML. Dropping that file into `scenarios/<slug>/` or pushing it as an OCI artifact with the `haytham`
CLI (Plan 09) carries the exact content the version identifies.

## Scope

This is the versioning-and-export half of Plan 24. Pushing to and importing from an OCI registry at
runtime, and a public marketplace with browse/rate/share, need registry credentials and per-user
accounts, so they are deferred until that infrastructure is available. Export here produces the same
artifact the CLI already pushes, so the registry step is a credentialed `haytham scenario push` away.
