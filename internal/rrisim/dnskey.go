package rrisim

import (
	"encoding/base64"
	"strconv"
	"strings"
)

// DNSKEY handling for domain CREATE, UPDATE, CHHOLDER and CHPROV. The value
// format and the flag/protocol/algorithm lists follow the DENIC Domain data
// object description (MEDIUM confidence, ledgered). No DS or zone-signing
// checks are performed.

const maxDnskeys = 20

var dnskeyAlgorithms = map[int]bool{3: true, 5: true, 6: true, 7: true, 8: true, 10: true, 12: true, 13: true, 14: true}

// ParseDnskeys validates and normalises dnskey values. It returns the
// normalised entries or the error code to report.
func ParseDnskeys(vals []string) ([]string, *Code) {
	bad := func(c Code) ([]string, *Code) { return nil, &c }
	if len(vals) == 0 {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		p := strings.Fields(v)
		if len(p) != 4 || len(v) < 30 || len(v) > 999 {
			return bad(CodeDnskeyFormat)
		}
		flags, e1 := strconv.Atoi(p[0])
		proto, e2 := strconv.Atoi(p[1])
		alg, e3 := strconv.Atoi(p[2])
		if e1 != nil || e2 != nil || e3 != nil {
			return bad(CodeDnskeyFormat)
		}
		if (flags != 256 && flags != 257) || proto != 3 || !dnskeyAlgorithms[alg] {
			return bad(CodeDnskeyInvalid)
		}
		if _, err := base64.StdEncoding.DecodeString(p[3]); err != nil {
			return bad(CodeDnskeyInvalid)
		}
		norm := strings.Join(p, " ")
		if seen[norm] {
			return bad(CodeDnskeyInvalid)
		}
		seen[norm] = true
		out = append(out, norm)
	}
	if len(out) > maxDnskeys {
		return bad(CodeDnskeyInvalid)
	}
	return out, nil
}

// dnskeyWarnings reports whether any key lacks the SEP flag (flags 256).
func dnskeyWarnings(keys []string) bool {
	for _, k := range keys {
		if strings.HasPrefix(k, "256 ") {
			return true
		}
	}
	return false
}

// dnskeyMsgs returns the warning messages for the given normalised keys.
func dnskeyMsgs(keys []string) []Msg {
	if dnskeyWarnings(keys) {
		return []Msg{CodeDnskeySEP.Msg()}
	}
	return nil
}
