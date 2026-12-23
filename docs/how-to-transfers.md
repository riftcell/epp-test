# Domain transfers with vendor extensions

The core domain transfer flow (request, approve, reject, cancel, query, auto-approval) is described in [how-to-domains.md](how-to-domains.md#transfer). This page covers what the internetx profile adds: a `domainrobot:domaintransfer` payload on the request and a `nackReason` on reject. It needs `--profile internetx --mode=stateful`. Runnable samples are in [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go); run them with `go test -tags unit ./examples/admin -run TestInternetx`.

Confidence: both rules are `guess` in the [evidence ledger](profiles/internetx.md#evidence-ledger). The element shapes come from the vendored InterNetX XSD (`ext_domainrobot.xsd`); what InterNetX does with the values is not documented, so the apply and skip rules below are the mock's own.

## Switches

None. This is a profile fix: with the internetx profile selected, a transfer request or reject that carries the elements behaves as described, and one without them is unchanged. Under other profiles the elements are ignored (the transfer answers as it did before). The hostAttr form of a nameserver in the payload is applied only when `--host-attr` is on (it is under `--lifecycle-defaults`).

## PROF-23: the domaintransfer payload

**Problem.** The InterNetX client sends the new nameservers, registrant and contacts together with the transfer request. The mock accepted the request but dropped them.

**Switch on.** Flag `--profile internetx`. Env var `EPP_MOCK_PROFILE=internetx`. Go option `epp.WithProfile("internetx")` in `pkg/mock/epp`. eppmock option `eppmock.WithProfile("internetx")`. Profile-file key `base: internetx`. The hostAttr form of `ns` also needs the hostAttr option, see [how-to-domains.md](how-to-domains.md#obj-09-inline-nameservers-hostattr).

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed. This is a profile fix and is always on under internetx; other profiles ignore the extension.

**Request and response.** The request from the gaining registrar, with the authInfo and the extension:

```xml
<transfer op="request"><domain:transfer xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:authInfo><domain:pw>pw-ex</domain:pw></domain:authInfo></domain:transfer></transfer><extension><domainrobot:domaintransfer xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0" xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domainrobot:ns><domain:hostObj>ns1.other.net</domain:hostObj><domain:hostObj>ns2.other.net</domain:hostObj></domainrobot:ns><domainrobot:registrant>rb-con1</domainrobot:registrant><domainrobot:contact type="tech">rb-con2</domainrobot:contact><domainrobot:nsEntry>ns9.other.net</domainrobot:nsEntry></domainrobot:domaintransfer></extension>
```

The response is the usual 1001 (or 1000 when the transfer is immediate). The payload is kept with the pending transfer and applied when the transfer completes, by auto-approval, an immediate transfer, an explicit approve, or the approval of a pending action.

Validation at request time (the objects are not looked up yet):

| Code | Cause |
|---|---|
| 2001 | Unexpected child element, stray text, or a repeated `ns` or `registrant` element |
| 2005 | `registrant` or `contact` id not 3 to 16 characters, `contact` type not `admin`, `tech` or `billing`, bad host name or address, `nackReason` outside 1 to 6 |

Error reasons start with the rule id in square brackets, `[internetx.transfer.domaintransfer]`.

Apply rules when the transfer completes. Each part is applied on its own, for the gaining registrar:

- `ns` replaces the nameservers (hostObj form, or hostAttr form when the hostAttr option is on).
- `registrant` replaces the registrant, `contact` elements replace the contacts.
- A part is skipped when it cannot be applied: an object does not exist, belongs to another registrar, or the nameserver count is not 0 or 2 to 13. A hostAttr-form `ns` is skipped when hostAttr is off. The transfer still completes; there is no error.
- `nsEntry` is stored and shown in the admin `/state` (as `ext.nsEntry` of a pending transfer) and has no effect on the domain.

A pending transfer with a payload can be seeded and read back: `transfers: [{domain, to, ext: {ns, nsAttr, registrant, contacts, nsEntry}}]`.

**Poll message.** A reject carries `domainrobot:nackReason` 1 to 6 and the poll text names it, for example `Transfer rejected. (nackReason 3)`.

**Source and confidence.** Ledger rules `internetx.transfer.domaintransfer` and `internetx.transfer.nackreason`, confidence `guess`. Source: `ext_domainrobot.xsd` `domainTransferType` (InterNetX/epp-schema-files). Sample: `TestInternetx_TransferExtensionApplied` in [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go).

## foa3Notify on transfer requests

**Problem.** InterNetX tells the losing registrar about a transfer request with a `domainrobot:foa3Notify` extension on the poll message. Request EVT-08.

**Switch on.** Poll format `profile` with the internetx profile. Without it the request message is unchanged.
- Flag: `--poll-format=profile` (with `--profile internetx`).
- Env var: `EPP_MOCK_POLL_FORMAT=profile`.
- Go option: `epp.WithPollFormat("profile")` in pkg/mock/epp.
- eppmock option: `eppmock.WithPollFormat("profile")` (image 1.5.0 or newer).
- Profile-file key: `defaults: poll_format`.

**Lifecycle defaults.** Yes. `--lifecycle-defaults` sets the poll format to `profile` for internetx, so the extension appears without the explicit option.

**Request and response.** A transfer request by another registrar queues the poll message for the sponsor. It keeps the RFC `domain:trnData` in `resData` and adds, in `<extension>`:

```xml
<domainrobot:foa3Notify xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:domain>example.com</domainrobot:domain><domainrobot:providerName>EPP Mock</domainrobot:providerName><domainrobot:transferStart>2026-01-01T00:00:00Z</domainrobot:transferStart><domainrobot:gainingRegistrar>reg-b</domainrobot:gainingRegistrar></domainrobot:foa3Notify>
```

**Poll message.** Only the request message carries it. Later transfer messages (approve, reject, cancel) get a `domainrobot:job` extension with a generated `svTRID` instead; see [Poll formats](how-to-polling.md#poll-formats). The document is validated against the vendored InterNetX XSD.

**Source and confidence.** Ledger: `internetx.transfer.foa3`. Source: `ext_domainrobot.xsd` (`inferred` for the element shape; `guess` for the values and for when it is sent). Sample: `TestPollFormat_InternetxTransferFoa3Notify` in [`examples/admin/poll_format_test.go`](../examples/admin/poll_format_test.go).

## nackReason on reject

Problem: when the losing registrar rejects a transfer, InterNetX gives a reason code.

Request (the sponsor rejects):

```xml
<transfer op="reject"><domain:transfer xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>other.com</domain:name></domain:transfer></transfer>
<extension><domainrobot:domain xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:nackReason>3</domainrobot:nackReason></domainrobot:domain></extension>
```

`nackReason` is an integer from 1 to 6 (the XSD restriction; the meaning of the six values is not documented). Anything else, such as `0`, `7`, `x` or an empty element, answers 2005 and the transfer stays pending. An absent element is fine. The value is recorded with the transfer and appended to the reject poll message that the gaining registrar receives: `Transfer rejected. (nackReason 3)`. Without a `nackReason` the text is the usual `Transfer rejected.`.

The InterNetX poll message format for transfers (a `domainrobot` payload in the message) is not modelled; only the text suffix is.

Sample: `TestInternetx_TransferExtensionApplied` (subtest `reject with nackReason`). Ledger: `internetx.transfer.nackreason`. Source: `ext_domainrobot.xsd` `domainType/nackReason`. Confidence: guess.
