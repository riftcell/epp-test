# DENIC RRI Stateful Mock: Evidence Ledger

Every behaviour of the stateful RRI mock is documentation-based, not OT&E-verified. This page lists each message code the mock can emit and each behavioural decision, with its source and a confidence level, so you can judge how far to trust a result. See [How-To: DENIC RRI](how-to-denic-rri.md#stateful-mode) for how to run the mock.

## Sources

| Label | Meaning |
|-------|---------|
| DENIC-29 handbook | The DENIC-29 RRI handbook pages at docs.denic.de |
| go-rriclient v1.26.0 | Source and tests of the official DENIC Go client (shown as `go-rriclient mockserver` in the code table) |
| mock assumption | The mock's own choice where the documents say nothing; it uses a code from a mock-only range |

Confidence: HIGH means stated directly in the source; MEDIUM means inferred from examples or the client; LOW or MEDIUM-LOW means a guess you should confirm against the real registry.

## Message codes

The table is generated from the code and checked by a test. Regenerate it with `go test -tags unit -run TestLedgerDoc ./internal/rrisim/ -update`.

<!-- ledger:codes:start -->
| ID | Key | Text | Source | Confidence |
| --- | --- | --- | --- | --- |
| 83000000010 | ERROR | Please login first | go-rriclient mockserver | MEDIUM |
| 53000020002 | ERROR | Unauthorized request | DENIC-29 handbook | HIGH |
| 63000000006 | ERROR | The request has an invalid key/value pair format | DENIC-29 handbook | HIGH |
| 63000040110 | ERROR | Keyword "Action" cannot be recognized | DENIC-29 handbook | HIGH |
| 63000060102 | ERROR | Inadmissible value for keyword "Action" | DENIC-29 handbook | HIGH |
| 63000040410 | ERROR | Keyword "Version" cannot be recognized | DENIC-29 handbook | LOW |
| 63000060402 | ERROR | Inadmissible value for keyword "Version" | DENIC-29 handbook | MEDIUM |
| 63000060008 | ERROR | Invalid characters in request | DENIC-29 handbook | MEDIUM |
| 63000060015 | ERROR | Value too long | DENIC-29 handbook | MEDIUM |
| 83000000000 | ERROR | Request too long | DENIC-29 handbook | MEDIUM |
| 63000000012 | ERROR | Unknown Error | DENIC-29 handbook | HIGH |
| 53380042010 | ERROR | Keyword "Domain" cannot be recognized | DENIC-29 handbook | HIGH |
| 63310062007 | ERROR | Inadmissible value for keyword "Domain" | DENIC-29 handbook | HIGH |
| 53380062206 | ERROR | Domain and Domain-Ace do not match | DENIC-29 handbook | MEDIUM |
| 63310062004 | ERROR | Domain already exists | DENIC-29 handbook | HIGH |
| 63300062009 | ERROR | Domain doesn't exist | DENIC-29 handbook | HIGH |
| 63300022003 | ERROR | This domain is administered by another provider | DENIC-29 handbook | HIGH |
| 56310082011 | ERROR | Domain "Status" is "redemptionPeriod" | DENIC-29 handbook | HIGH |
| 66310082014 | ERROR | Domain is not in Redemption Grace Period | DENIC-29 handbook | HIGH |
| 53300102920 | ERROR | Occurrences of keyword "Nserver" out of range [min: 2, max: 13] | DENIC-29 handbook | HIGH |
| 63300062905 | ERROR | Duplicate name server | DENIC-29 handbook | MEDIUM |
| 53300102902 | ERROR | Glue record (IP address) required for name server inside the domain | DENIC-29 handbook | MEDIUM |
| 33300102900 | WARNING | The provided DNS data are not acceptable. Domain "Status" is "failed". | DENIC-29 handbook | HIGH |
| 53000080013 | INFO | Domain "Status" is "connect" | DENIC-29 handbook | MEDIUM |
| 16330088732 | INFO | An action determines the removal of the AuthInfo | DENIC-29 handbook | HIGH |
| 13000000011 | INFO | Request was processed in test environment - not valid in real world [testing platform] | DENIC-29 handbook | HIGH |
| 53000060009 | ERROR | At least one Contact does not exist | DENIC-29 handbook | HIGH |
| 63200020603 | ERROR | This Contact is administered by another provider | DENIC-29 handbook | HIGH |
| 63300080700 | ERROR | Contact with wrong value for "Type" | DENIC-29 handbook | HIGH |
| 63300060005 | ERROR | Same contact used twice in one role | DENIC-29 handbook | HIGH |
| 63300080013 | ERROR | Too many contacts | DENIC-29 handbook | HIGH |
| 63200040702 | ERROR | Keyword "Type" must occur exactly once | DENIC-29 handbook | HIGH |
| 63200040802 | ERROR | Keyword "Name" cannot be recognized | DENIC-29 handbook | HIGH |
| 63200041102 | ERROR | Keyword "PostalCode" cannot be recognized | DENIC-29 handbook | HIGH |
| 63200041202 | ERROR | Keyword "City" cannot be recognized | DENIC-29 handbook | HIGH |
| 63200041302 | ERROR | Keyword "CountryCode" cannot be recognized | DENIC-29 handbook | HIGH |
| 63200060702 | ERROR | Inadmissible value for keyword "Type" | DENIC-29 handbook | HIGH |
| 63200061302 | ERROR | Inadmissible value for keyword "CountryCode" | DENIC-29 handbook | HIGH |
| 63200061603 | ERROR | Inadmissible value for keyword "Email" | DENIC-29 handbook | HIGH |
| 63450063902 | ERROR | Inadmissible value for keyword "Recursive" | DENIC-29 handbook | HIGH |
| 99000000001 | ERROR | Handle must start with the RegAcc id [mock: assumption, unverified] | mock assumption | LOW |
| 99000000002 | ERROR | Contact handle already exists [mock: assumption, unverified] | mock assumption | LOW |
| 99000000003 | ERROR | At least one holder is required [mock: assumption, unverified] | mock assumption | LOW |
| 99000000004 | ERROR | Holder does not match the registered holder, use CHHOLDER [mock: assumption, unverified] | mock assumption | LOW |
| 99000000005 | ERROR | Too many holders (1-5) [mock: assumption, unverified] | mock assumption | LOW |
| 99000000006 | ERROR | Action is not supported by the stateful mock [mock: assumption, unverified] | mock assumption | LOW |
| 63600063502 | ERROR | Inadmissible MsgType | DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table | HIGH |
| 63650063607 | ERROR | This message is not the oldest | DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table | HIGH |
| 63650063609 | ERROR | MsgId does not exist | DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table | HIGH |
| 63650043610 | ERROR | Keyword MsgId cannot be recognized | DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table | HIGH |
| 63391048502 | ERROR | AuthInfoHash must appear once | DENIC-29 handbook | HIGH |
| 63391048602 | ERROR | AuthInfoExpire must appear once | DENIC-29 handbook | HIGH |
| 63391068503 | ERROR | AuthInfoHash invalid format | DENIC-29 handbook | HIGH |
| 63391068603 | ERROR | AuthInfoExpire invalid format | DENIC-29 handbook | HIGH |
| 63391068704 | ERROR | AuthInfo1 already exists | DENIC-29 handbook | HIGH |
| 63393068704 | ERROR | AuthInfo2 already exists | DENIC-29 handbook | HIGH |
| 63370088701 | ERROR | AuthInfo does not match | DENIC-29 handbook | HIGH |
| 63370048700 | ERROR | Keyword AuthInfo cannot be recognized | DENIC-29 handbook | HIGH |
| 56000088709 | ERROR | Specified AuthInfo2 does not exist | DENIC-29 handbook | HIGH |
| 63380063209 | ERROR | Illegal operation on own domain | DENIC-29 handbook | HIGH |
| 53370080005 | ERROR | Required change provider request data is missing | DENIC-29 handbook | HIGH |
| 66300068803 | ERROR | Dnskey invalid format | DENIC-29 handbook | HIGH |
| 66300068807 | ERROR | "Dnskey" invalid | DENIC-29 handbook | HIGH |
| 46000108827 | WARNING | Secure Entry Point flag should be set in DNSKEY | DENIC-29 handbook | HIGH |
| 99000000007 | ERROR | AuthInfo1 expiry must be within 1..30 days [mock: assumption, unverified] | mock assumption | LOW |
| 99000000008 | ERROR | TRANSIT is not possible for a failed domain [mock: assumption, unverified] | mock assumption | LOW |
| 99000000009 | ERROR | Domain is already administered by DENIC, operation not allowed [mock: assumption, unverified] | mock assumption | LOW |
<!-- ledger:codes:end -->

## Behaviour rows

| Behaviour | Mock does | Source | Confidence |
|-----------|-----------|--------|------------|
| Nameserver count outside 2 to 13 | The command fails with the nameserver count error; nothing is stored. It is not treated as failed-on-create. | DENIC-29 handbook, domain data object | HIGH |
| Predelegation failure on CREATE | Success plus a WARNING `33300102900`; the domain is stored with status `failed` and a deletion deadline | DENIC-29 handbook, error parsing and domain status | HIGH |
| Predelegation failure on UPDATE | Success plus the same WARNING; status becomes `failed` and the window restarts. The handbook UPDATE page says the request is rejected, so the two pages conflict. | mock assumption | MEDIUM-LOW |
| Abuse contact and general request | Optional, 0 to 1 each; holders 1 to 5, all distinct | DENIC-29 handbook, domain data object | HIGH |
| End of the failed window | The name is removed and free again, with no redemption period | mock assumption | LOW |
| DELETE | Domain enters the redemption period until the configured length passes; RESTORE by the deleting account brings it back | DENIC-29 handbook | HIGH |
| INFO of a contact owned by another account | Only Handle and Type are shown | mock assumption | LOW |
| INFO of a free name | `63300062009` (the handbook lists it for UPDATE, CHHOLDER and DELETE, not INFO) | mock assumption | LOW |
| Login failure | `83000000010` | go-rriclient v1.26.0 | MEDIUM |
| `Recursive` in INFO | Optional, default true, although the handbook marks it mandatory; the official client never sends it | go-rriclient v1.26.0 | MEDIUM-LOW |
| Contact phone number | Not enforced | DENIC-29 handbook, verification section | MEDIUM |
| Handle prefix rule | A handle must start with the caller's account id; enforced only for users named `DENIC-<digits>` | DENIC-29 handbook, contact data object | MEDIUM |
| Times | Rendered as RFC 3339 UTC from the virtual clock | go-rriclient v1.26.0 sample responses | MEDIUM |
| `denic-test` preset | Redemption and failed window 24 hours, fixed AuthInfo2 code `secret`, the test-platform INFO line on answers | DENIC "Access to the RRI" test environment page | HIGH |
| AuthInfo1 creation | Client-chosen code, stored as a SHA-256 hash; one per domain; only the administering RegAcc may create it | DENIC-29 handbook, CREATE-AUTHINFO1 page | HIGH |
| AuthInfo1 expiry range and boundary | Expiry date accepted from today+1 to today+30 days (UTC date of the virtual clock); the code stops working at 00:00 UTC of the expiry date. Out of range answers the mock code `99000000007` | mock assumption (assumption, unverified) | LOW |
| AuthInfo1 verification deadline lines | INFO lines `16350000040` and `16350000041` are not emitted; the verification process is out of scope | mock assumption (assumption, unverified) | LOW |
| AuthInfo2 creation | Any RegAcc may request it; one per domain; the sponsor gets an `authinfo2notify` queue message; no notice for a DENIC-administered domain | DENIC-29 handbook, CREATE-AUTHINFO2 page | HIGH |
| AuthInfo2 value | Random 16 characters, or `secret` under `denic-test`; the length is not enforced for seeded codes | `denic-test` test environment page | MEDIUM |
| CHPROV data | Holder, general request, abuse contact and nameservers must be the gaining RegAcc's own; wrong or missing AuthInfo fails; own domains cannot be taken over | DENIC-29 handbook, CHPROV page | HIGH |
| AuthInfo consumption | AuthInfo1 use deletes AuthInfo1; AuthInfo2 use deletes both | DENIC-29 handbook, CHPROV page | HIGH |
| Holder change clears AuthInfo | The mock clears all AuthInfo on any holder change, including CHPROV; this is stricter than what the handbook states | mock assumption (assumption, unverified) | LOW |
| Redemption and CHPROV | From `redemptionPeriod` only an AuthInfo2 requested after the DELETE works | DENIC-29 handbook, CHPROV page | HIGH |
| CREATE-AUTHINFO1 in redemption | Refused with `56310082011` | mock assumption (assumption, unverified) | LOW |
| `Created` after CHPROV from redemption | Kept unchanged | mock assumption (assumption, unverified) | LOW |
| `54300062506` | Never emitted; the handbook does not say when it applies | DENIC-29 handbook | LOW |
| TRANSIT effects | Previous RegAcc loses access, AuthInfo1 removed, AuthInfo2 kept, general request and abuse contact removed, `disconnect` replaces the nameservers | DENIC-29 handbook, TRANSIT page | HIGH |
| TRANSIT details the handbook leaves open | Status becomes `connect`, holders are kept, the replacement nameserver is the constant `ns.transit.denic.invalid`, a failed domain is refused with `99000000008`, an invalid `disconnect` value reuses `63450063902`, redemption reuses `56310082011`, no queue message is sent | mock assumption (assumption, unverified) | LOW |
| Queue reads and deletes | One message per read, oldest-only delete, per RegAcc; error ids as in the code table | DENIC-29 handbook, queue pages | HIGH |
| Empty queue reply | Answers only `Msgcnt: 0` | mock assumption (assumption, unverified) | LOW |
| `Msgcnt` with a type filter | Counts only messages of the filtered type | mock assumption (assumption, unverified) | LOW |
| `authinfoexpire` message | Emitted by the settle step to the sponsor when an unused AuthInfo1 expires | mock assumption (assumption, unverified) | LOW |
| Seed-only queue types | `authinfo2delete`, `domaindelete`, `expire`, `expirewarning` and `contactdelete` are never produced by the mock, only seeded | mock assumption | LOW |
| DNSKEY syntax | `flags protocol algorithm base64key` with the documented flag, protocol and algorithm lists; DS records and the zone are not checked | DENIC-29 handbook, domain data object | MEDIUM |
| DNSKEY flags 256 | Accepted with WARNING `46000108827` | DENIC-29 handbook | MEDIUM |
| DNSKEY on INFO | Returned as literal `DNSKEY` fields; go-rriclient v1.26.0 has no typed field | go-rriclient v1.26.0 | MEDIUM |
| NIS 2 verification blocks | Seed-only; shown in contact INFO for the owner and after each holder block in domain INFO for the sponsor | DENIC-29 handbook; placement is a mock assumption (assumption, unverified) | LOW |
| Metrics series | `rri_mock_*` names and labels are defined by the mock and do not exist at DENIC | mock design | n/a |
| Reserved sponsor `DENIC` | Login as `DENIC` is refused, because it stands for DENIC administration after TRANSIT | mock assumption | LOW |
| LOGOUT before login | Accepted; the server then closes the connection | mock assumption (assumption, unverified) | LOW |
| CHECK of a malformed name | Success with status `invalid`; CHECK without a domain field fails | mock assumption (assumption, unverified) | LOW |
