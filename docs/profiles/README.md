# Registry profiles

> **Status:** named profiles are documentation-based, not OT&E-verified. They are modelled on public registry documentation; they are not "compatible with" any registry.

A registry profile makes `mock-epp-server` (and the in-process `pkg/mock/epp` server) behave like a specific registry in the places where registries differ from the RFC baseline: extensions, contact rules, transfer behaviour, fees.

| Profile | What it adds | Lowest confidence rule | Doc |
|---------|--------------|------------------------|-----|
| `generic` (default) | RFC baseline, no registry-specific rules | n/a | none |
| `nicat` | at-ext-verification contact extension, immediate authInfo transfer | inferred | [nicat.md](nicat.md) |
| `internetx` | fee-1.0 check answers, domainrobot contact extension, contact tightening | guess | [internetx.md](internetx.md) |
| `eurid` | contact-ext type rule, 40-day authInfo validity; lowest confidence of all profiles | guess | [eurid.md](eurid.md) |

## Selecting a profile

| Surface | How |
|---------|-----|
| CLI | `mock-epp-server --profile nicat` |
| Environment | `EPP_MOCK_PROFILE=nicat` (the flag wins over the env var) |
| In Go | `epp.NewSimServer(t, epp.WithProfile("nicat"))` |

Named profiles need `--mode=stateful`. With `--mode=stateless` the server exits with code 2 and `profile X requires --mode=stateful`. An unknown profile name also exits 2.

`--profile` selects registry behaviour. It is unrelated to `--fault-profile`, which loads a YAML file of injected faults (delays, disconnects, malformed frames). You can use both together.

`epp.WithStrictServices()` (CLI `--strict-services`) rejects services the server did not offer. A profile's extension URIs join the offered set, so a client that does not declare them gets 2307 (objects) or 2103 (extensions).

## Defaults and overrides

Precedence, lowest to highest: built-in default, profile, environment variable, explicit flag; with `--lifecycle-defaults` the built-in set sits between the default and the profile file, and an explicit value, including `0` and `none`, always wins.

- `nicat` sets immediate transfer. An explicit `--transfer-window`, `EPP_MOCK_TRANSFER_WINDOW` or `WithTransferWindow` turns that off.
- `eurid` sets a 40-day authInfo validity. There is no flag for it.

`--lifecycle-defaults` (`EPP_MOCK_LIFECYCLE_DEFAULTS`) applies a per-profile set of grace, lock and RGP values; see [lifecycle defaults and none](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

At startup the server logs each value the profile set and each profile default you overrode.

## Fixes by profile

`always` means the fix is on whenever the profile is selected; `lifecycle-defaults` means it needs `--lifecycle-defaults` or the explicit option. Details per profile: [eurid](eurid.md#fixes-in-v15), [nicat](nicat.md#fixes-in-v15), [internetx](internetx.md#fixes-in-v15).

| Fix | eurid | nicat | internetx |
|---|---|---|---|
| PROF-17 | always | - | - |
| PROF-18 | lifecycle-defaults | - | - |
| PROF-19 | - | always | - |
| PROF-20 | - | always | - |
| PROF-21 | - | always | - |
| PROF-22 | - | always | - |
| PROF-23 | - | - | always |
| PROF-25 | always | - | - |
| PROF-26 | lifecycle-defaults | - | - |
| PROF-27 | lifecycle-defaults | - | - |
| PROF-28 | lifecycle-defaults | - | - |
| OBJ-09 | - | lifecycle-defaults | lifecycle-defaults |
| EVT-10 | lifecycle-defaults | lifecycle-defaults | lifecycle-defaults |

## How you see a profile at runtime

- The greeting `svID` is `epp-mock <name>: documentation-based, not OT&E-verified`. The generic profile keeps `Mock EPP Server`.
- After the unchanged `mock-epp-server listening on` line, the server logs `mock-epp-server: profile=<name> (documentation-based, not OT&E-verified; N guess rules active)`.
- A rule at confidence `guess` logs once, the first time it fires.
- A rejection names the rule in `<extValue><reason>`, for example `[eurid.contact.type] contact-ext type is required`.
- `GET /info` on the admin listener (same bearer token as `/state`) returns `{"profile":"nicat","provenance":"documentation-based, not OT&E-verified","guess_rules":0,"rules":12}`. `/healthz` is unchanged.

## Evidence ledger

Every profile rule has an entry in `internal/eppsim/profile/data/<name>/ledger.yaml`:

| Field | Meaning |
|-------|---------|
| `id` | Rule id, for example `nicat.verification.report.required` |
| `confidence` | `documented` (stated in a cited source), `inferred` (derived from sources that do not state it directly) or `guess` (no source; a placeholder). `verified` is reserved for rules confirmed against a real OT&E and is rejected by the gate until that exists. |
| `description` | What the rule does |
| `source` | `url`, `section`, `retrieved` |

The gate test runs in `make test-unit`. It fails on a missing source, a `verified` entry, an orphan ledger id (no code uses it) and an unknown id (code uses an id with no ledger entry). The per-rule tables in the profile docs are generated; regenerate them with `go generate ./internal/eppsim/profile`. A drift test fails if they are stale.

To add or change a rule:

1. Add the ledger entry with an honest confidence and a source.
2. Add a `Rule...` constant for the id in the profile's Go file.
3. Reference the constant where the rule fires (`Reject` or `Fire`).
4. Run `go generate ./internal/eppsim/profile` and commit the regenerated docs.

Skipping a step makes the gate fail on an orphan or unknown id.

User-defined profile files (`--profile-file`) are described in [../profile-files.md](../profile-files.md); they are excluded from the generated profile docs and the evidence gate.

## Layering

Commands pass through `fault -> fixture -> replay -> profile -> core`. A fixture that matches always wins over a profile answer, which is how you pin exact values. See [how-to-fixtures.md](../how-to-fixtures.md#pinning-internetx-fee-prices).
