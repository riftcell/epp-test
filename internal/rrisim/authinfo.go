package rrisim

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"regexp"
	"strings"
	"time"
)

const authInfo2Alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
const authInfo2Len = 16

var hex64 = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// matchAuthInfo reports whether plain matches an unexpired AuthInfo1 (kind 1,
// SHA-256 hex compare) or AuthInfo2 (kind 2, plaintext compare) of d.
func matchAuthInfo(d *Domain, plain string, now time.Time) (kind int, ok bool) {
	if plain == "" {
		return 0, false
	}
	if d.AuthInfo2 != nil && notExpired(d.AuthInfo2.Expires, now) && ctEq(d.AuthInfo2.Code, plain) {
		return 2, true
	}
	if d.AuthInfo1 != nil && notExpired(d.AuthInfo1.Expires, now) {
		sum := sha256.Sum256([]byte(plain))
		if ctEq(strings.ToLower(d.AuthInfo1.Hash), hex.EncodeToString(sum[:])) {
			return 1, true
		}
	}
	return 0, false
}

func randomAuthInfo2() string {
	limit := big.NewInt(int64(len(authInfo2Alphabet)))
	b := make([]byte, authInfo2Len)
	for i := range b {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			panic(err) // crypto/rand failure is unrecoverable
		}
		b[i] = authInfo2Alphabet[n.Int64()]
	}
	return string(b)
}

// CreateAuthInfo1 handles CREATE-AUTHINFO1: the sponsor stores a hash with an
// expiry date of 1..30 days from the virtual date.
func (r *Registry) CreateAuthInfo1(q Request) Response {
	return withCTID(q, r.createAuthInfo1(q))
}

func (r *Registry) createAuthInfo1(q Request) Response {
	hs, es := nonEmpty(q.all("authinfohash")), nonEmpty(q.all("authinfoexpire"))
	if len(hs) != 1 {
		return Failure(CodeAuthInfoHashOnce)
	}
	if len(es) != 1 {
		return Failure(CodeAuthInfoExpireOnce)
	}
	hash := strings.TrimSpace(hs[0])
	if !hex64.MatchString(hash) {
		return Failure(CodeAuthInfoHashBad)
	}
	day, err := time.Parse("20060102", strings.TrimSpace(es[0]))
	if err != nil {
		return Failure(CodeAuthInfoExpireBad)
	}
	name, _, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return Failure(CodeDomainNotExist)
	}
	if d.Sponsor != q.RegAcc || d.Transit {
		return Failure(CodeOtherProvider, name)
	}
	if d.Status == StatusRedemption {
		return Failure(CodeInRedemption, name)
	}
	if d.AuthInfo1 != nil {
		return Failure(CodeAuthInfo1Exists)
	}
	today := now.UTC().Truncate(24 * time.Hour)
	if day.Before(today.Add(24*time.Hour)) || day.After(today.Add(30*24*time.Hour)) {
		return Failure(CodeMockAuthInfoExpireRange)
	}
	d.AuthInfo1 = &AuthInfo1{Hash: strings.ToLower(hash), Expires: day.UTC()}
	d.Changed = now
	resp := Response{Result: "success", Fields: []KV{{"AuthInfoExpire", ts(day)}}}
	resp.Messages = append(resp.Messages, statusMessages(d.Status, d.Changed)...)
	r.testInfo(&resp)
	return resp
}

// CreateAuthInfo2 handles CREATE-AUTHINFO2: any logged-in RegAcc may create
// it; the sponsor is notified through its queue.
func (r *Registry) CreateAuthInfo2(q Request) Response {
	return withCTID(q, r.createAuthInfo2(q))
}

func (r *Registry) createAuthInfo2(q Request) Response {
	name, _, f := parseDomainName(q)
	if f != nil {
		return *f
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	d, ok := r.domains[name]
	if !ok {
		return Failure(CodeDomainNotExist)
	}
	if d.AuthInfo2 != nil {
		return Failure(CodeAuthInfo2Exists)
	}
	code := r.cfg.AuthInfo2Fixed
	if code == "" {
		code = randomAuthInfo2()
	}
	exp := now.Add(30 * 24 * time.Hour)
	d.AuthInfo2 = &AuthInfo2{Code: code, Expires: exp}
	if d.Sponsor != "" && d.Sponsor != DenicSponsor {
		r.enqueueLocked(d.Sponsor, "authinfo2notify", now, d.Name, d.ACE)
	}
	resp := Response{Result: "success", Fields: []KV{{"AuthInfoExpire", ts(exp)}}}
	r.testInfo(&resp)
	return resp
}

// AuthInfo2Of returns the stored AuthInfo2 code (admin/test access only).
func (r *Registry) AuthInfo2Of(domain string) (code string, expires time.Time, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settleLocked(r.Now())
	n := normName(domain)
	d, found := r.domains[n]
	if !found {
		for _, cand := range r.domains {
			if normName(cand.ACE) == n {
				d, found = cand, true
				break
			}
		}
	}
	if !found || d.AuthInfo2 == nil {
		return "", time.Time{}, false
	}
	return d.AuthInfo2.Code, d.AuthInfo2.Expires, true
}
