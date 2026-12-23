# User profile files

A profile file defines your own registry profile as data-only YAML. It is user-defined and **not verified** against any registry: the mock only does what the file and its base profile say. Stateful mode only.

| Surface | Name |
|---------|------|
| Flag | `--profile-file <path>` |
| Env var | `EPP_MOCK_PROFILE_FILE` |
| Go (eppmock) | `WithProfileFile(path)`, `WithProfileFileBytes(b)` (image >= 1.4.0) |
| In-container path used by eppmock | `/etc/epp-mock/profile.yaml` |

`--profile-file` is exclusive with `--profile` (exit 2) and needs stateful mode. In eppmock the two options are exclusive with each other, with `WithProfile` and with `ModeStateless`.

## Schema

All keys are strict: an unknown key fails startup with a line number.

```yaml
name: acme                 # required; ^[a-z0-9][a-z0-9_-]{0,31}$; not generic|nicat|internetx|eurid
base: nicat                # optional; generic|nicat|internetx|eurid; default generic
ext_uris:                  # optional; list REPLACES the base list
  - uri: urn:example:ext-1.0
defaults:
  transfer_immediate: true         # scalar or {value: true, rules: [..]} (rules ignored)
  auth_info_ttl: 720h              # positive duration
  grace: true
  add_grace: 120h                  # positive durations
  renew_grace: 120h
  auto_renew_grace: 1080h
  transfer_grace: 120h
  exdate_mode: autorenew
  transfer_lock: 1440h             # >= 0 (0 = no lock)
  contact_transfer: true
  rgp: true
  delete_grace: 120h               # >= 0
  quarantine: 960h                 # duration, 0 or none = off; not with rgp or delete_grace
  host_attr: true                  # accept domain:hostAttr inline nameservers (default off)
  restore_mode: request            # report (default) or request; anything else is refused
  poll_format: profile             # generic (default) or profile; anything else is refused
fees: {currency: EUR, prices: [{tld: example, command: create, amount: "12.00"}], premium: {prefix: x, amount: "99.00"}}
contact: {types: {values: [person, org]}}
poll_messages:
  purge: "Domain {name} purged on {date}."
```

## Inheritance

An absent key inherits the base profile's value. A present list (`ext_uris`, `fees.prices`, `contact.types.values`) replaces the base list entirely; scalars replace. The base's rules and evidence ledger are reused.

## Where the profile is labelled

- Greeting svID: `epp-mock <name>: user-defined profile (file)`.
- `GET /info`: `source=file`, the base, and provenance `user-defined, not verified`.
- The startup log names the file, base and settings applied.

## Lifecycle defaults and precedence

`defaults` feeds the lifecycle settings (grace periods, exdate mode, transfer lock, contact transfer, RGP, delete grace). An explicit flag, env var or eppmock option beats the profile in both directions, and the startup log notes each override. `grace: true` needs `rgp` from the profile or flags, otherwise startup fails (exit 1). To switch off a profile's `contact_transfer` from eppmock, use `WithArgs("-contact-transfer=false")`; there is no dedicated option.

`none` is accepted for `add_grace`, `renew_grace`, `auto_renew_grace`, `transfer_grace`, `transfer_lock` and `delete_grace` and disables that window; a grace `0` is still rejected in profile files. With `--lifecycle-defaults`, a file whose `base:` is a built-in profile inherits that profile's lifecycle set and the file's own values win per setting; a file with `base: generic` has no base set. See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

`poll_format` selects how server-initiated poll messages look (`generic` or `profile`; see [how-to-polling.md](how-to-polling.md#poll-formats)). An explicit `--poll-format`, `EPP_MOCK_POLL_FORMAT` or `WithPollFormat` beats the file, and the file beats the built-in lifecycle set that `--lifecycle-defaults` applies. An invalid value is refused at load.

## Poll message templates (`poll_messages`)

Templates change only the `<msg>` text of a message. The class still needs to be enabled with `--poll-events`. Wording is user-defined and unverified.

| Class | Placeholders |
|-------|--------------|
| `purge` | `{name}`, `{date}`, `{registrar}` |
| `expiry` | `{name}`, `{date}`, `{exdate}`, `{registrar}` |
| `autorenew` | `{name}`, `{date}`, `{exdate}`, `{registrar}` |
| `restore` | `{name}`, `{date}`, `{registrar}`, `{result}` |
| `status` | `{name}`, `{date}`, `{registrar}`, `{status}`, `{action}` |
| `domain_transfer` | `{name}`, `{date}`, `{registrar}`, `{status}` |
| `contact_transfer` | `{name}`, `{date}`, `{registrar}`, `{status}` |
| `registry_lock` | `{name}`, `{date}`, `{registrar}`, `{status}` |
| `registry_unlock` | `{name}`, `{date}`, `{registrar}`, `{status}` |
| `suspend` | `{name}`, `{date}`, `{registrar}` |
| `reinstate` | `{name}`, `{date}`, `{registrar}` |
| `contact_cleanup` | `{id}`, `{date}`, `{registrar}` |
| `quarantine_purge` | `{name}`, `{date}`, `{registrar}` |
| `pending_action` | `{name}`, `{date}`, `{registrar}`, `{action}`, `{result}` |
| `verification_open`, `verification_hold`, `verification_close`, `verification_delete` | `{domain}`, `{registrar}`, `{opened}`, `{deactivation}`, `{deletion}` |

Literal `{` and `}` are not supported. A template is at most 512 bytes, non-empty, without control characters. Unset classes keep the generic text. `pending_action` is a template class only: pending-action messages come from `--pending-actions`, not from `--poll-events`. The four `verification_*` classes are template classes only as well: verification case messages are always queued, see [how-to-nicat-deletion.md](how-to-nicat-deletion.md#verification-cases). A user profile with `base: eurid` inherits the built-in eurid wording for the five registry event classes, and keys in the file win per class.

## Limits

256 KiB maximum, a single YAML document, strict keys. Built-in profiles are unchanged, and user profiles are not part of the generated profile docs.
