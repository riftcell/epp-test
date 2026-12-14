package store

import (
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// DSRecord is one secDNS-1.1 dsData record (RFC 5910 §4.1). Digest is canonical upper-case hex, so equality
// is case-insensitive on the wire (Research Pitfall 7). Comparable: used with == and slices.Contains.
type DSRecord struct {
	KeyTag, Alg, DigestType int
	Digest                  string
}

// DSInput is a dsData record as sent; "" means the element was missing.
type DSInput struct{ KeyTag, Alg, DigestType, Digest string }

// DSChange is the secDNS:update payload (RFC 5910 §5.2.5). RemAll=true clears all records (all=false is a no-op,
// per RFC 5910 "A value of boolean false will do nothing"). MaxSigLife nil = unchanged.
type DSChange struct {
	RemAll     bool
	Rem, Add   []DSInput
	MaxSigLife *string
}

// DefaultMaxDSRecords is the default cap on DS records per domain (D-15).
const DefaultMaxDSRecords = 8

const (
	maxKeyTag = 65535
	maxByte   = 255
)

// dsLabel renders a record as "keyTag/alg/digestType/digest" for extValue.
func dsLabel(d DSRecord) string {
	return fmt.Sprintf("%d/%d/%d/%s", d.KeyTag, d.Alg, d.DigestType, d.Digest)
}

func dsInt(field, raw string, hi int, what string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errf(KindMissing, "secDNS:"+field, field+" is required")
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > hi {
		return 0, errf(KindSyntax, "secDNS:"+field, field+" must be an integer "+what)
	}
	return n, nil
}

// ParseDS validates one dsData record as sent and returns it in canonical form.
func ParseDS(in DSInput) (DSRecord, error) {
	var d DSRecord
	var err error
	if d.KeyTag, err = dsInt("keyTag", in.KeyTag, maxKeyTag, "0-65535"); err != nil {
		return DSRecord{}, err
	}
	if d.Alg, err = dsInt("alg", in.Alg, maxByte, "0-255"); err != nil {
		return DSRecord{}, err
	}
	if d.DigestType, err = dsInt("digestType", in.DigestType, maxByte, "0-255"); err != nil {
		return DSRecord{}, err
	}
	dg := strings.TrimSpace(in.Digest)
	if dg == "" {
		return DSRecord{}, errf(KindMissing, "secDNS:digest", "digest is required")
	}
	d.Digest = strings.ToUpper(dg)
	if err := validDSSyntax(d); err != nil {
		return DSRecord{}, err
	}
	if err := checkDigestLength(d); err != nil {
		return DSRecord{}, err
	}
	return d, nil
}

// validDSSyntax checks ranges and that the digest is non-empty even-length hex. Used by ParseDS and invariants.
func validDSSyntax(d DSRecord) error {
	if d.KeyTag < 0 || d.KeyTag > maxKeyTag {
		return errf(KindSyntax, "secDNS:keyTag", "keyTag must be an integer 0-65535")
	}
	if d.Alg < 0 || d.Alg > maxByte {
		return errf(KindSyntax, "secDNS:alg", "alg must be an integer 0-255")
	}
	if d.DigestType < 0 || d.DigestType > maxByte {
		return errf(KindSyntax, "secDNS:digestType", "digestType must be an integer 0-255")
	}
	if d.Digest == "" {
		return errf(KindSyntax, "secDNS:digest", "digest must be hexadecimal")
	}
	if _, err := hex.DecodeString(d.Digest); err != nil {
		return errf(KindSyntax, "secDNS:digest", "digest must be an even number of hexadecimal characters")
	}
	return nil
}

// checkDigestLength enforces the fixed digest lengths of digestType 1 (40), 2 (64) and 4 (96).
func checkDigestLength(d DSRecord) error {
	want := map[int]int{1: 40, 2: 64, 4: 96}[d.DigestType]
	if want != 0 && len(d.Digest) != want {
		return errf(KindPolicy, "secDNS:digest",
			fmt.Sprintf("digestType %d needs a %d-character hex digest", d.DigestType, want))
	}
	return nil
}

// parseMaxSigLife parses maxSigLife (RFC 5910: 1 to 2147483647).
func parseMaxSigLife(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > math.MaxInt32 {
		return 0, errf(KindSyntax, "secDNS:maxSigLife", "maxSigLife must be an integer 1-2147483647")
	}
	return n, nil
}

// applyDSChange applies rem (or rem all) and then add, per RFC 5910 order. cur is not modified. maxDS <= 0 = no cap.
func applyDSChange(cur []DSRecord, ch DSChange, maxDS int) ([]DSRecord, error) {
	rem := make([]DSRecord, 0, len(ch.Rem))
	for _, in := range ch.Rem {
		r, err := ParseDS(in)
		if err != nil {
			return nil, err
		}
		rem = append(rem, r)
	}
	add := make([]DSRecord, 0, len(ch.Add))
	for _, in := range ch.Add {
		a, err := ParseDS(in)
		if err != nil {
			return nil, err
		}
		add = append(add, a)
	}
	work := slices.Clone(cur)
	if ch.RemAll {
		work = nil
	} else {
		for _, r := range rem {
			i := slices.Index(work, r)
			if i < 0 {
				return nil, errf(KindNotFound, dsLabel(r), "DS record does not exist")
			}
			work = slices.Delete(work, i, i+1)
		}
	}
	for _, a := range add {
		if slices.Contains(work, a) {
			return nil, errf(KindExists, dsLabel(a), "DS record already exists")
		}
		work = append(work, a)
	}
	if maxDS > 0 && len(work) > maxDS {
		return nil, errf(KindPolicy, "secDNS:dsData", fmt.Sprintf("at most %d DS records per domain (max-ds-records)", maxDS))
	}
	return nilIfEmpty(work), nil
}
