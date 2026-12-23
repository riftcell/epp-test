package rrisim

import (
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

// Domain status values.
const (
	StatusConnect    = "connect"
	StatusFailed     = "failed"
	StatusRedemption = "redemptionPeriod"
	StatusFree       = "free"
	StatusInvalid    = "invalid"
)

// Contact types.
const (
	TypePerson  = "PERSON"
	TypeOrg     = "ORG"
	TypeRequest = "REQUEST"
)

// Default windows.
const (
	DefaultRedemption   = 720 * time.Hour
	DefaultFailedWindow = 720 * time.Hour
)

// Nserver is a name server with optional glue addresses.
type Nserver struct {
	Host  string // lowercase, no trailing dot
	Addrs []string
}

// AuthInfo1 is the hashed AuthInfo (phase 36 fills it).
type AuthInfo1 struct {
	Hash    string
	Expires time.Time
}

// AuthInfo2 is the plain AuthInfo2 code.
type AuthInfo2 struct {
	Code    string
	Expires time.Time
}

// Contact is a DENIC contact object.
type Contact struct {
	Handle, Owner, Type, Name, Organisation string
	Address                                 []string
	PostalCode, City, CountryCode           string
	Email                                   []string
	Phone, URITemplate                      string
	Changed                                 time.Time
	Verification                            []Verification
}

// Verification is one contact verification record.
type Verification struct {
	Claims                           []string
	Result, Reference                string
	Timestamp                        time.Time
	Evidence, Method, TrustFramework string
}

// QueueMsg is one message in a RegAcc queue.
type QueueMsg struct {
	ID, Type    string
	Time        time.Time
	Domain, ACE string
	Fields      []KV
	Seq         int64
}

// Domain is a DENIC domain object.
type Domain struct {
	Name, ACE, Sponsor string
	Holders            []string
	GeneralRequest     string
	AbuseContact       string
	Nservers           []Nserver
	Status             string
	Created, Changed   time.Time
	FailedDeadline     time.Time // non-zero only while Status==failed
	RedemptionEnd      time.Time // set only in redemptionPeriod
	DeletedBy          string
	WasFailed          bool
	AuthInfo1          *AuthInfo1
	AuthInfo2          *AuthInfo2
	Dnskeys            []string // normalised "<flags> <protocol> <algorithm> <base64>"
	Transit            bool
}

// Policy lists names whose predelegation check fails.
type Policy struct{ FailingNameservers, FailingDomains []string }

// Config configures the simulator.
type Config struct {
	Clock                    *simtime.Clock // required
	Redemption, FailedWindow time.Duration  // 0 -> defaults
	Policy                   Policy
	Users                    map[string]string // regacc -> lower-case md5 hex; empty = open login
	Preset                   string            // "", "generic" or "denic-test"
	AuthInfo2Fixed           string            // "secret" under denic-test
	TestPlatformInfo         bool              // emit CodeTestEnv INFO on success
}

func normName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.TrimSuffix(s, ".")
}

func inList(list []string, v string) bool {
	v = normName(v)
	for _, e := range list {
		if normName(e) == v {
			return true
		}
	}
	return false
}

func (p Policy) failsNS(host string) bool     { return inList(p.FailingNameservers, host) }
func (p Policy) failsDomain(name string) bool { return inList(p.FailingDomains, name) }

func (p Policy) clone() Policy {
	return Policy{
		FailingNameservers: append([]string(nil), p.FailingNameservers...),
		FailingDomains:     append([]string(nil), p.FailingDomains...),
	}
}

func (d Domain) clone() Domain {
	c := d
	c.Holders = append([]string(nil), d.Holders...)
	if d.Nservers != nil {
		c.Nservers = make([]Nserver, len(d.Nservers))
		for i, n := range d.Nservers {
			c.Nservers[i] = Nserver{Host: n.Host, Addrs: append([]string(nil), n.Addrs...)}
		}
	}
	c.Dnskeys = append([]string(nil), d.Dnskeys...)
	if d.AuthInfo1 != nil {
		a := *d.AuthInfo1
		c.AuthInfo1 = &a
	}
	if d.AuthInfo2 != nil {
		a := *d.AuthInfo2
		c.AuthInfo2 = &a
	}
	return c
}
