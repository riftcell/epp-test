package seed

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// MaskedAuthInfo replaces authInfo in exports; on load it means "generate" (D-15).
const MaskedAuthInfo = "********"

// Seed is the seed-file schema. The same DTO serves GET /state, so /state output reloads as a seed.
type Seed struct {
	Clock     *ClockInfo `yaml:"clock,omitempty" json:"clock,omitempty"` // informational (emitted by /state), ignored on load
	Contacts  []Contact  `yaml:"contacts,omitempty" json:"contacts,omitempty"`
	Hosts     []Host     `yaml:"hosts,omitempty" json:"hosts,omitempty"`
	Domains   []Domain   `yaml:"domains,omitempty" json:"domains,omitempty"`
	Transfers []Transfer `yaml:"transfers,omitempty" json:"transfers,omitempty"`
	// ContactTransfers are pending contact transfers (requires contact transfer mode).
	ContactTransfers []ContactTransfer `yaml:"contactTransfers,omitempty" json:"contactTransfers,omitempty"`
	Messages         []Message         `yaml:"messages,omitempty" json:"messages,omitempty"`
	// Pending lists pending actions awaiting approval. It is emitted by /state for visibility and accepted but
	// ignored on load, so a state export can be fed back as a seed.
	Pending []PendingInfo `yaml:"pending,omitempty" json:"pending,omitempty"`
}

// PendingInfo is one pending action in a state export.
type PendingInfo struct {
	Domain    string   `yaml:"domain" json:"domain"`
	Kind      string   `yaml:"kind" json:"kind"`
	Requester string   `yaml:"requester" json:"requester"`
	ClTRID    string   `yaml:"clTRID,omitempty" json:"clTRID,omitempty"`
	SvTRID    string   `yaml:"svTRID,omitempty" json:"svTRID,omitempty"`
	At        DateSpec `yaml:"at,omitempty" json:"at,omitempty"`
}

// ClockInfo is the informational clock block.
type ClockInfo struct {
	Start string `yaml:"start,omitempty" json:"start,omitempty"`
	Now   string `yaml:"now,omitempty" json:"now,omitempty"`
	Mode  string `yaml:"mode,omitempty" json:"mode,omitempty"`
}

// Contact is a seeded contact.
type Contact struct {
	ID         string       `yaml:"id" json:"id"`
	ClID       string       `yaml:"clID,omitempty" json:"clID,omitempty"`
	CrID       string       `yaml:"crID,omitempty" json:"crID,omitempty"`
	UpID       string       `yaml:"upID,omitempty" json:"upID,omitempty"`
	CrDate     DateSpec     `yaml:"crDate,omitempty" json:"crDate,omitempty"`
	UpDate     DateSpec     `yaml:"upDate,omitempty" json:"upDate,omitempty"`
	AuthInfo   string       `yaml:"authInfo,omitempty" json:"authInfo,omitempty"`
	Statuses   []string     `yaml:"statuses,omitempty" json:"statuses,omitempty"`
	PostalInfo []PostalInfo `yaml:"postalInfo,omitempty" json:"postalInfo,omitempty"`
	Voice      string       `yaml:"voice,omitempty" json:"voice,omitempty"`
	VoiceExt   string       `yaml:"voiceExt,omitempty" json:"voiceExt,omitempty"`
	Fax        string       `yaml:"fax,omitempty" json:"fax,omitempty"`
	FaxExt     string       `yaml:"faxExt,omitempty" json:"faxExt,omitempty"`
	Email      string       `yaml:"email,omitempty" json:"email,omitempty"`
	Disclose   *Disclose    `yaml:"disclose,omitempty" json:"disclose,omitempty"`
	TrDate     DateSpec     `yaml:"trDate,omitempty" json:"trDate,omitempty"` // last transfer completion; requires contact transfer mode
}

// PostalInfo is one contact postal block.
type PostalInfo struct {
	Type string `yaml:"type,omitempty" json:"type,omitempty"`
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	Org  string `yaml:"org,omitempty" json:"org,omitempty"`
	Addr Addr   `yaml:"addr,omitempty" json:"addr,omitempty"`
}

// Addr is a postal address.
type Addr struct {
	Street []string `yaml:"street,omitempty" json:"street,omitempty"`
	City   string   `yaml:"city,omitempty" json:"city,omitempty"`
	SP     string   `yaml:"sp,omitempty" json:"sp,omitempty"`
	PC     string   `yaml:"pc,omitempty" json:"pc,omitempty"`
	CC     string   `yaml:"cc,omitempty" json:"cc,omitempty"`
}

// Disclose is a contact disclosure policy.
type Disclose struct {
	Flag     bool              `yaml:"flag" json:"flag"`
	Elements []DiscloseElement `yaml:"elements,omitempty" json:"elements,omitempty"`
}

// DiscloseElement is one disclose child; Name maps to the store's Local.
type DiscloseElement struct {
	Name string `yaml:"name" json:"name"`
	Type string `yaml:"type,omitempty" json:"type,omitempty"`
}

// Host is a seeded host.
type Host struct {
	Name     string   `yaml:"name" json:"name"`
	ClID     string   `yaml:"clID,omitempty" json:"clID,omitempty"`
	CrID     string   `yaml:"crID,omitempty" json:"crID,omitempty"`
	UpID     string   `yaml:"upID,omitempty" json:"upID,omitempty"`
	CrDate   DateSpec `yaml:"crDate,omitempty" json:"crDate,omitempty"`
	UpDate   DateSpec `yaml:"upDate,omitempty" json:"upDate,omitempty"`
	Statuses []string `yaml:"statuses,omitempty" json:"statuses,omitempty"`
	Addrs    []string `yaml:"addrs,omitempty" json:"addrs,omitempty"`
}

// Domain is a seeded domain.
type Domain struct {
	Name       string          `yaml:"name" json:"name"`
	ClID       string          `yaml:"clID,omitempty" json:"clID,omitempty"`
	CrID       string          `yaml:"crID,omitempty" json:"crID,omitempty"`
	UpID       string          `yaml:"upID,omitempty" json:"upID,omitempty"`
	CrDate     DateSpec        `yaml:"crDate,omitempty" json:"crDate,omitempty"`
	UpDate     DateSpec        `yaml:"upDate,omitempty" json:"upDate,omitempty"`
	ExDate     DateSpec        `yaml:"exDate,omitempty" json:"exDate,omitempty"`
	TrDate     DateSpec        `yaml:"trDate,omitempty" json:"trDate,omitempty"`
	DeleteAt   DateSpec        `yaml:"deleteAt,omitempty" json:"deleteAt,omitempty"`
	AuthInfo   string          `yaml:"authInfo,omitempty" json:"authInfo,omitempty"`
	Statuses   []string        `yaml:"statuses,omitempty" json:"statuses,omitempty"`
	Registrant string          `yaml:"registrant,omitempty" json:"registrant,omitempty"`
	Contacts   []DomainContact `yaml:"contacts,omitempty" json:"contacts,omitempty"`
	NS         []string        `yaml:"ns,omitempty" json:"ns,omitempty"`
	// NSAttr lists inline nameservers (hostAttr form); requires --host-attr and excludes ns.
	NSAttr []HostAttr `yaml:"nsAttr,omitempty" json:"nsAttr,omitempty"`
	// Withdrawn marks a domain withdrawn to the profile's pseudo-registrar (nic.at); clID must be that registrar.
	// ZD is the zd flag given with the withdraw and requires withdrawn.
	Withdrawn  bool          `yaml:"withdrawn,omitempty" json:"withdrawn,omitempty"`
	ZD         *bool         `yaml:"zd,omitempty" json:"zd,omitempty"`
	DSData     []DSData      `yaml:"dsData,omitempty" json:"dsData,omitempty"`         // secDNS-1.1 dsData (RFC 5910 element names)
	MaxSigLife int           `yaml:"maxSigLife,omitempty" json:"maxSigLife,omitempty"` // seconds; requires dsData
	RGP        *RGP          `yaml:"rgp,omitempty" json:"rgp,omitempty"`               // RGP sub-state; requires pendingDelete and --rgp
	Grace      []GraceWindow `yaml:"grace,omitempty" json:"grace,omitempty"`           // active grace windows; requires --rgp --grace
	// ScheduledDelete is a EURid scheduled delete date; excludes pendingDelete. Quarantine marks a quarantined domain;
	// requires pendingDelete and --quarantine, excludes rgp and scheduledDelete.
	ScheduledDelete DateSpec        `yaml:"scheduledDelete,omitempty" json:"scheduledDelete,omitempty"`
	Quarantine      *SeedQuarantine `yaml:"quarantine,omitempty" json:"quarantine,omitempty"`
	// Case is an open verification case; excludes pendingDelete, rgp and quarantine.
	Case *SeedCase `yaml:"case,omitempty" json:"case,omitempty"`
	// RegistryLock marks the domain registry locked; the three lock statuses must be listed in Statuses and are all
	// owned unless RegistryLockOwned names a subset (statuses that pre-existed the lock are then not owned).
	RegistryLock      bool     `yaml:"registryLock,omitempty" json:"registryLock,omitempty"`
	RegistryLockOwned []string `yaml:"registryLockOwned,omitempty" json:"registryLockOwned,omitempty"`
	// Suspended marks the domain suspended; serverHold must be listed in Statuses. HoldPreset means serverHold
	// pre-existed the suspension, so reinstate leaves it.
	Suspended  bool `yaml:"suspended,omitempty" json:"suspended,omitempty"`
	HoldPreset bool `yaml:"holdPreset,omitempty" json:"holdPreset,omitempty"`
}

// SeedCase is an open verification case. Held means the serverHold step has run; HoldAdded that the case owns
// serverHold (it must then be listed in the domain statuses).
type SeedCase struct {
	Opened       DateSpec `yaml:"opened,omitempty" json:"opened,omitempty"`
	Deactivation DateSpec `yaml:"deactivation" json:"deactivation"`
	Deletion     DateSpec `yaml:"deletion" json:"deletion"`
	Held         bool     `yaml:"held,omitempty" json:"held,omitempty"`
	HoldAdded    bool     `yaml:"hold_added,omitempty" json:"hold_added,omitempty"`
}

// SeedQuarantine is a domain's quarantine window; Start defaults to deleteAt and End to Start plus the configured duration.
type SeedQuarantine struct {
	Start DateSpec `yaml:"start,omitempty" json:"start,omitempty"`
	End   DateSpec `yaml:"end,omitempty" json:"end,omitempty"`
}

// GraceWindow is an active grace window; Type is addPeriod, renewPeriod, autoRenewPeriod or transferPeriod.
type GraceWindow struct {
	Type string   `yaml:"type" json:"type"`
	End  DateSpec `yaml:"end" json:"end"`
}

// DSData is one secDNS-1.1 dsData record.
type DSData struct {
	KeyTag     int    `yaml:"keyTag" json:"keyTag"`
	Alg        int    `yaml:"alg" json:"alg"`
	DigestType int    `yaml:"digestType" json:"digestType"`
	Digest     string `yaml:"digest" json:"digest"`
}

// RGP is a domain's RGP sub-state (RFC 3915). The delete time is the domain's deleteAt.
type RGP struct {
	Status             string   `yaml:"status" json:"status"`                                             // redemptionPeriod | pendingRestore | pendingDelete
	ResTime            DateSpec `yaml:"resTime,omitempty" json:"resTime,omitempty"`                       // pendingRestore only; default clock now
	PendingDeleteStart DateSpec `yaml:"pendingDeleteStart,omitempty" json:"pendingDeleteStart,omitempty"` // pendingDelete only; default clock now
}

// DomainContact links a domain to a contact.
type DomainContact struct {
	Type string `yaml:"type" json:"type"`
	ID   string `yaml:"id" json:"id"`
}

// HostAttr is one inline nameserver with optional glue addresses.
type HostAttr struct {
	Name  string   `yaml:"name" json:"name"`
	Addrs []string `yaml:"addrs,omitempty" json:"addrs,omitempty"`
}

// TransferExt is the vendor payload stored with a pending transfer (internetx domaintransfer).
type TransferExt struct {
	NS         []string        `yaml:"ns,omitempty" json:"ns,omitempty"`
	NSAttr     []HostAttr      `yaml:"nsAttr,omitempty" json:"nsAttr,omitempty"`
	Registrant string          `yaml:"registrant,omitempty" json:"registrant,omitempty"`
	Contacts   []DomainContact `yaml:"contacts,omitempty" json:"contacts,omitempty"`
	NSEntry    []string        `yaml:"nsEntry,omitempty" json:"nsEntry,omitempty"`
}

// Transfer is a pending transfer; Period is "1y".."10y" or "12m".."120m" (default 1y).
type Transfer struct {
	Domain string   `yaml:"domain" json:"domain"`
	To     string   `yaml:"to,omitempty" json:"to,omitempty"` // gaining clID
	ReDate DateSpec `yaml:"reDate,omitempty" json:"reDate,omitempty"`
	Period string   `yaml:"period,omitempty" json:"period,omitempty"`
	// Ext is the vendor transfer payload applied when the transfer completes; NackReason is a vendor reject
	// reason 1..6 recorded with the request.
	Ext        *TransferExt `yaml:"ext,omitempty" json:"ext,omitempty"`
	NackReason int          `yaml:"nackReason,omitempty" json:"nackReason,omitempty"`
}

// ContactTransfer is a pending contact transfer.
type ContactTransfer struct {
	Contact string   `yaml:"contact" json:"contact"`
	To      string   `yaml:"to,omitempty" json:"to,omitempty"` // gaining clID
	ReDate  DateSpec `yaml:"reDate,omitempty" json:"reDate,omitempty"`
}

// Message is a poll message. ID is informational and ignored on load.
type Message struct {
	ID       string        `yaml:"id,omitempty" json:"id,omitempty"`
	ClID     string        `yaml:"clID,omitempty" json:"clID,omitempty"`
	QDate    DateSpec      `yaml:"qDate,omitempty" json:"qDate,omitempty"`
	Msg      string        `yaml:"msg,omitempty" json:"msg,omitempty"`
	ResData  string        `yaml:"resData,omitempty" json:"resData,omitempty"` // raw XML, trusted
	Ext      string        `yaml:"ext,omitempty" json:"ext,omitempty"`         // raw extension XML, trusted
	Transfer *TransferData `yaml:"transfer,omitempty" json:"transfer,omitempty"`
	Pan      *PanData      `yaml:"panData,omitempty" json:"panData,omitempty"`
}

// PanData is the domain:panData payload of a purge/restore result poll message.
type PanData struct {
	Name   string   `yaml:"name" json:"name"`
	Result bool     `yaml:"result" json:"result"`
	Date   DateSpec `yaml:"date,omitempty" json:"date,omitempty"`
	ClTRID string   `yaml:"clTRID,omitempty" json:"clTRID,omitempty"`
	SvTRID string   `yaml:"svTRID,omitempty" json:"svTRID,omitempty"`
}

// TransferData is the trnData payload of a transfer poll message.
type TransferData struct {
	Object   string   `yaml:"object,omitempty" json:"object,omitempty"` // "" = domain, "contact"
	Name     string   `yaml:"name,omitempty" json:"name,omitempty"`
	TrStatus string   `yaml:"trStatus,omitempty" json:"trStatus,omitempty"`
	ReID     string   `yaml:"reID,omitempty" json:"reID,omitempty"`
	ReDate   DateSpec `yaml:"reDate,omitempty" json:"reDate,omitempty"`
	AcID     string   `yaml:"acID,omitempty" json:"acID,omitempty"`
	AcDate   DateSpec `yaml:"acDate,omitempty" json:"acDate,omitempty"`
	ExDate   DateSpec `yaml:"exDate,omitempty" json:"exDate,omitempty"`
}

// Parse decodes a YAML (or JSON) seed strictly: unknown keys are errors carrying the line number.
func Parse(name string, data []byte) (*Seed, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Seed
	if err := dec.Decode(&s); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty seed", name)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &s, nil
}

// LoadFile reads and parses a seed file.
func LoadFile(path string) (*Seed, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied seed path
	if err != nil {
		return nil, fmt.Errorf("read seed: %w", err)
	}
	return Parse(path, data)
}
