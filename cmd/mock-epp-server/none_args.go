package main

import (
	"os"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// noneFlags are the duration flags that accept the literal none.
var noneFlags = map[string]bool{
	"add-grace": true, "renew-grace": true, "autorenew-grace": true, "transfer-grace": true,
	"transfer-lock": true, "contact-cleanup-interval": true, "quarantine": true, "delete-grace": true, "rgp-redemption": true, "rgp-pending-delete": true, "rgp-pending-restore": true,
}

// noneLiteral is store.DurationNone as time.ParseDuration input, so the stock duration flags parse it and
// the flag usage text stays unchanged.
const noneLiteral = "-9223372036854775808ns"

// rewriteNoneArgs returns args with the value none replaced by noneLiteral for the flags in noneFlags
// (forms -f=none, --f=none, -f none, --f none). It stops at a literal "--" and never mutates args.
func rewriteNoneArgs(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i := 0; i < len(out); i++ {
		a := out[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if k, v, ok := strings.Cut(name, "="); ok {
			if noneFlags[k] && strings.EqualFold(strings.TrimSpace(v), "none") {
				out[i] = a[:len(a)-len(v)] + noneLiteral
			}
			continue
		}
		if noneFlags[name] && i+1 < len(out) && strings.EqualFold(strings.TrimSpace(out[i+1]), "none") {
			out[i+1] = noneLiteral
			i++
		}
	}
	return out
}

// envDurationNone is envDuration that also accepts none (-> store.DurationNone). Other negative values and
// unparsable values return the same error text as envDuration.
func envDurationNone(envKey string, fallback time.Duration) (time.Duration, error) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(envKey)), "none") {
		return store.DurationNone, nil
	}
	return envDuration(envKey, fallback)
}
