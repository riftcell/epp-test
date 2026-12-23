package rrisim

import "regexp"

var (
	handleRe = regexp.MustCompile(`^(DENIC-[0-9]+)-([A-Za-z0-9._-]+)$`)
	regAccRe = regexp.MustCompile(`^DENIC-[0-9]+$`)
)

// ParseHandle splits a handle like DENIC-1000042-P1 into registrar account
// and contact code.
func ParseHandle(s string) (regAcc, code string, ok bool) {
	if len(s) < 9 || len(s) > 32 {
		return "", "", false
	}
	m := handleRe.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// IsDenicRegAcc reports whether user looks like a DENIC registrar account id.
func IsDenicRegAcc(user string) bool { return regAccRe.MatchString(user) }
