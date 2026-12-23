# EPP Result Codes (mock-epp-server)

In stateful mode (the default since v1.3) every response code and message comes from one table in `internal/eppsim/result`. This page is generated from that table; a unit test fails if they differ.

Codes marked "RFC-derived, interpreted" are where RFC 5730 requires rejection but names no code; the mock uses the closest §3 code.

Error responses carry an RFC 5730 §2.6 `<extValue>` with the offending item in `<value>` and an explanation in `<reason>`. Stateless mode (`--mode=stateless`) keeps the v1.2.2 texts, so its 2200 reads "Authentication error; server closing connection".

<!-- BEGIN result-codes (generated: go test -tags unit ./internal/eppsim/result -run TestDocsTableInSync -update) -->
| Code | Message | RFC reference |
|---|---|---|
| 1000 | Command completed successfully | RFC 5730 §3 |
| 1001 | Command completed successfully; action pending | RFC 5730 §3 |
| 1300 | Command completed successfully; no messages | RFC 5730 §3; §2.9.2.3 |
| 1301 | Command completed successfully; ack to dequeue | RFC 5730 §3; §2.9.2.3 |
| 1500 | Command completed successfully; ending session | RFC 5730 §3; §2.9.1.2 |
| 2000 | Unknown command | RFC 5730 §3 |
| 2001 | Command syntax error | RFC 5730 §3 |
| 2002 | Command use error | RFC 5730 §3; §2.9.1.1 (login inside a session: RFC-derived, interpreted) |
| 2003 | Required parameter missing | RFC 5730 §3 |
| 2004 | Parameter value range error | RFC 5730 §3 |
| 2005 | Parameter value syntax error | RFC 5730 §3 |
| 2100 | Unimplemented protocol version | RFC 5730 §3; §2.9.1.1 |
| 2101 | Unimplemented command | RFC 5730 §3 |
| 2102 | Unimplemented option | RFC 5730 §3; §2.9.1.1 (unsupported lang: RFC-derived, interpreted) |
| 2103 | Unimplemented extension | RFC 5730 §3 |
| 2104 | Billing failure | RFC 5730 §3 |
| 2106 | Object is not eligible for transfer | RFC 5730 §3 |
| 2200 | Authentication error | RFC 5730 §3; §2.9.1.1 |
| 2201 | Authorization error | RFC 5730 §3 |
| 2202 | Invalid authorization information | RFC 5730 §3 |
| 2300 | Object pending transfer | RFC 5730 §3 |
| 2301 | Object not pending transfer | RFC 5730 §3 |
| 2302 | Object exists | RFC 5730 §3 |
| 2303 | Object does not exist | RFC 5730 §3 |
| 2304 | Object status prohibits operation | RFC 5730 §3 |
| 2305 | Object association prohibits operation | RFC 5730 §3 |
| 2306 | Parameter value policy error | RFC 5730 §3 |
| 2307 | Unimplemented object service | RFC 5730 §3; §2.9.1.1 (undeclared or unoffered service: RFC-derived, interpreted) |
| 2400 | Command failed | RFC 5730 §3 |
<!-- END result-codes -->

## DNSSEC and RGP

The secDNS-1.1 and rgp-1.0 commands use these codes. Details are in [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md).

| Code | Used for |
|---|---|
| 2003 | `secDNS:create` without `dsData`; restore report missing a required field or not exactly two statements; update with no change |
| 2005 | DS field out of range or non-hex digest; maxSigLife out of range; malformed delTime or resTime |
| 2102 | `keyData`, `urgent="true"`, or an rgp command while RGP is off |
| 2103 | secDNS-1.0 namespace |
| 2201 | DS change or restore by a registrar that is not the sponsor |
| 2302 | Adding a DS record the domain already has |
| 2303 | Removing a DS record the domain does not have; restore of an unknown domain |
| 2304 | DS change on a prohibited or pendingDelete domain; restore in the wrong RGP state, including a report after a restore request under `--restore-mode=request` |
| 2306 | More DS records than `--max-ds-records`; digest length wrong for the digest type; maxSigLife with no DS record; restore mixed with other changes |

Restore in the wrong state answers 2304, not 2105. RFC 5730 defines 2105 as "object is not eligible for renewal", and RFC 3915 names no code for a restore that is not allowed.

## Object command rules (stateful)

| Situation | Code |
|---|---|
| Duplicate create (domain, contact, host) | 2302 |
| Unknown object | 2303 |
| Missing required element (contact id, postalInfo name/addr/city/cc, email, authInfo; host address for a subordinate host; update with nothing to change) | 2003 |
| Bad value syntax (contact id not 3-16 chars, cc not 2 letters, voice/fax not `+CC.number`, email without `@`, invalid or mismatched IP address, name that fails IDN/A-label conversion) | 2005 |
| postalInfo type other than `int`/`loc` | 2001 |
| Domain period outside 1-10 years / 12-120 months (create and renew), renew pushing exDate beyond 10 years from now (extValue domain:period), renew curExpDate not matching the current expiry date | 2306 |
| Domain delete with a delete grace configured (domain enters pendingDelete) | 1001 |
| domain:create without registrant; renew without curExpDate; empty registrant or authInfo in update chg | 2003 |
| hostAttr nameservers while `--host-attr` is off | 2102 |
| hostAttr (with `--host-attr`): mixed with hostObj on one domain, glue without an address, wrong count, duplicate name | 2306 |
| hostAttr `rem` of a nameserver that is not set | 2303 |
| Unknown registrant, contact or nameserver host in domain create/update (extValue names it) | 2303 |
| Command blocked by a status: client*/server* Update/Delete/RenewProhibited on the matching command (an update that removes the client prohibition is allowed; serverUpdateProhibited blocks every update); any update/renew/delete of a pendingDelete domain; subordinate host under a pendingDelete domain. Applies to domains, and to contact/host update and delete | 2304 |
| Deleting a contact or host referenced by a domain (extValue names the first domain), deleting a domain with subordinate hosts (extValue names the first host) | 2305 |
| Nameserver count other than 0 or 2-13 after create/update, duplicate nameserver or (type,id) contact in one command, nameserver or contact already set / not set, client add/rem of server*, ok, inactive, linked or pendingDelete | 2306 |
| Domain update/renew/delete by a non-sponsor | 2201 |
| Domain info with wrong authInfo | 2202 |
| More than one `int` or `loc` postalInfo, server-only or non-applicable status, status or address already set / not set, addresses on an external host | 2306 |
| Host under a served zone whose parent domain does not exist (extValue names the parent) | 2303 |
| Removing the last address of a subordinate host | 2305 |
| Update/delete by a non-sponsor; subordinate host created by someone other than the parent domain's sponsor | 2201 |
| Contact info with wrong authInfo | 2202 |
| Registry object limit (`-max-objects`) reached | 2400 |
| poll req with a message waiting | 1301 |
| poll req with an empty queue | 1300 |
| poll ack of a non-head or unknown msgID | 2303 |
| poll ack without msgID | 2003 |
| domain transfer request | 1001 |
| domain transfer approve, reject, cancel, query | 1000 |
| domain transfer request by the current sponsor | 2106 |
| domain transfer approve/reject/cancel/query by an unrelated registrar | 2201 |
| domain transfer request with wrong authInfo | 2202 |
| domain transfer request without authInfo | 2003 |
| domain transfer request while one is pending | 2300 |
| domain transfer approve/reject/cancel/query with nothing pending | 2301 |
| domain transfer request on a transfer-prohibited or pendingDelete domain; update, renew or delete while pendingTransfer | 2304 |
| domain transfer with a bad period or more than 10 years | 2306 |
| domain transfer with a missing or unknown op | 2001 |
| contact or host transfer | 2101 |

Statuses `ok` and `inactive` are derived (inactive = no nameservers; ok = nothing else), and `linked` is derived on contacts and hosts and may appear together with `ok`. Server statuses (`serverUpdateProhibited` and friends) can only be set through the in-process API (`SetServerStatus`/`ClearServerStatus`) until Phase 12. Renew date arithmetic clamps to month end (Jan 31 + 1 month = Feb 28/29, Feb 29 + 1 year = Feb 28) and repeated monthly renewals drift (Jan 31 -> Feb 28 -> Mar 28). A successful renew sets upID and upDate.

Served zones are the zones of registered domains (e.g. creating `example.com` makes `.com` served); a host under a served zone needs its parent domain, other hosts are external.

## Profile extension rules

| Situation | Code |
|---|---|
| nicat: renew or transfer of a domain with a scheduled delete, a second schedule, withdraw of a domain that is in a pending state | 2304 |
| nicat: `scheduledate` that is not `now` or `expiration`, `domain:zd` value not `0` or `1` | 2005 |
| nicat: `at-ext-domain:delete` without `scheduledate`, withdraw without `domain:name` or `domain:zd` | 2003 |
| nicat: `expiration` when exDate is not in the future | 2004 |
| nicat: withdraw by a registrar that is not the sponsor | 2201 |
| nicat: contact transfer of a contact with no authInfo | 2202 |
| internetx: `nackReason` outside 1 to 6, bad value in `domainrobot:domaintransfer` | 2005 |
| internetx: unexpected element or a repeated element in `domainrobot:domaintransfer` | 2001 |

See [how-to-nicat-deletion.md](how-to-nicat-deletion.md) and [how-to-transfers.md](how-to-transfers.md).
