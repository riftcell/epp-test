package registrar

// SecDNSNS is the DNSSEC extension namespace (RFC 5910). It mirrors the mock
// server's constant; exported here so pkg/ code never imports internal/.
const SecDNSNS = "urn:ietf:params:xml:ns:secDNS-1.1"

// RGPNS is the Registry Grace Period extension namespace (RFC 3915).
const RGPNS = "urn:ietf:params:xml:ns:rgp-1.0"
