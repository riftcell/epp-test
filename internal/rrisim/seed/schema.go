// Package seed defines the versioned seed schema of the RRI simulator. It is
// a pure data package and does not import the simulator.
package seed

import "time"

// Version is the supported seed schema version.
const Version = 1

// Seed is the initial (or exported) registry state.
type Seed struct {
	Version  int       `yaml:"version" json:"version"`
	Now      time.Time `yaml:"now,omitempty" json:"now,omitempty,omitzero"`
	Policy   *Policy   `yaml:"policy,omitempty" json:"policy,omitempty"`
	Contacts []Contact `yaml:"contacts,omitempty" json:"contacts,omitempty"`
	Domains  []Domain  `yaml:"domains,omitempty" json:"domains,omitempty"`
	// Queues maps a RegAcc id to its message queue.
	Queues map[string][]QueueMsg `yaml:"queues,omitempty" json:"queues,omitempty"`
}

// QueueField is one extra key/value line of a queue message.
type QueueField struct {
	K string `yaml:"k" json:"k"`
	V string `yaml:"v" json:"v"`
}

// QueueMsg is a seeded or exported queue message.
type QueueMsg struct {
	ID     string       `yaml:"id" json:"id"`
	Type   string       `yaml:"type" json:"type"`
	Time   time.Time    `yaml:"time" json:"time"`
	Domain string       `yaml:"domain,omitempty" json:"domain,omitempty"`
	ACE    string       `yaml:"ace,omitempty" json:"ace,omitempty"`
	Fields []QueueField `yaml:"fields,omitempty" json:"fields,omitempty"`
}

// Verification is one contact verification record; all seven fields are
// required (the DENIC client parser fails on any missing one).
type Verification struct {
	VerifiedClaim         []string  `yaml:"verifiedclaim" json:"verifiedclaim"`
	VerificationResult    string    `yaml:"verificationresult" json:"verificationresult"`
	VerificationReference string    `yaml:"verificationreference" json:"verificationreference"`
	VerificationTimestamp time.Time `yaml:"verificationtimestamp" json:"verificationtimestamp"`
	VerificationEvidence  string    `yaml:"verificationevidence" json:"verificationevidence"`
	VerificationMethod    string    `yaml:"verificationmethod" json:"verificationmethod"`
	TrustFramework        string    `yaml:"trustframework" json:"trustframework"`
}

// Policy lists names whose predelegation check fails.
type Policy struct {
	FailingNameservers []string `yaml:"failing_nameservers,omitempty" json:"failing_nameservers,omitempty"`
	FailingDomains     []string `yaml:"failing_domains,omitempty" json:"failing_domains,omitempty"`
}

// Contact is a seeded contact.
type Contact struct {
	Handle       string         `yaml:"handle" json:"handle"`
	RegAcc       string         `yaml:"regacc" json:"regacc"`
	Type         string         `yaml:"type" json:"type"`
	Name         string         `yaml:"name,omitempty" json:"name,omitempty"`
	Organisation string         `yaml:"organisation,omitempty" json:"organisation,omitempty"`
	Address      []string       `yaml:"address,omitempty" json:"address,omitempty"`
	PostalCode   string         `yaml:"postalcode,omitempty" json:"postalcode,omitempty"`
	City         string         `yaml:"city,omitempty" json:"city,omitempty"`
	CountryCode  string         `yaml:"countrycode,omitempty" json:"countrycode,omitempty"`
	Email        []string       `yaml:"email,omitempty" json:"email,omitempty"`
	Phone        string         `yaml:"phone,omitempty" json:"phone,omitempty"`
	URITemplate  string         `yaml:"uri_template,omitempty" json:"uri_template,omitempty"`
	Changed      time.Time      `yaml:"changed,omitempty" json:"changed,omitempty,omitzero"`
	Verification []Verification `yaml:"verification,omitempty" json:"verification,omitempty"`
}

// Nserver is a name server with optional glue.
type Nserver struct {
	Host  string   `yaml:"host" json:"host"`
	Addrs []string `yaml:"addrs,omitempty" json:"addrs,omitempty"`
}

// AuthInfo1 is the hashed AuthInfo.
type AuthInfo1 struct {
	Hash    string    `yaml:"hash,omitempty" json:"hash,omitempty"`
	Expires time.Time `yaml:"expires,omitempty" json:"expires,omitempty,omitzero"`
}

// AuthInfo2 is the plain AuthInfo2; exports carry Expires only.
type AuthInfo2 struct {
	Code    string    `yaml:"code,omitempty" json:"code,omitempty"`
	Expires time.Time `yaml:"expires,omitempty" json:"expires,omitempty,omitzero"`
}

// Domain is a seeded domain.
type Domain struct {
	Name           string     `yaml:"name" json:"name"`
	RegAcc         string     `yaml:"regacc" json:"regacc"`
	Holders        []string   `yaml:"holders,omitempty" json:"holders,omitempty"`
	GeneralRequest string     `yaml:"generalrequest,omitempty" json:"generalrequest,omitempty"`
	AbuseContact   string     `yaml:"abusecontact,omitempty" json:"abusecontact,omitempty"`
	Nservers       []Nserver  `yaml:"nservers,omitempty" json:"nservers,omitempty"`
	Status         string     `yaml:"status,omitempty" json:"status,omitempty"`
	Created        time.Time  `yaml:"created,omitempty" json:"created,omitempty,omitzero"`
	Changed        time.Time  `yaml:"changed,omitempty" json:"changed,omitempty,omitzero"`
	FailedDeadline time.Time  `yaml:"failed_deadline,omitempty" json:"failed_deadline,omitempty,omitzero"`
	RedemptionEnd  time.Time  `yaml:"redemption_end,omitempty" json:"redemption_end,omitempty,omitzero"`
	DeletedBy      string     `yaml:"deleted_by,omitempty" json:"deleted_by,omitempty"`
	WasFailed      bool       `yaml:"was_failed,omitempty" json:"was_failed,omitempty"`
	AuthInfo1      *AuthInfo1 `yaml:"authinfo1,omitempty" json:"authinfo1,omitempty"`
	AuthInfo2      *AuthInfo2 `yaml:"authinfo2,omitempty" json:"authinfo2,omitempty"`
	Dnskey         []string   `yaml:"dnskey,omitempty" json:"dnskey,omitempty"`
	Transit        bool       `yaml:"transit,omitempty" json:"transit,omitempty"`
}

// Verification enumerations, copied from go-rriclient v1.26.0
// pkg/rri/verification_information.go (not imported: the mock binary must not
// depend on the client library).
var (
	VerificationMethods   = []string{"auth", "electronic_document", "physical_document", "vdig", "bvr", "pvr", "data", "reachability"}
	VerificationEvidences = []string{"idcard", "passport", "population_register", "residence_permit",
		"proof_of_arrival", "drivers_licence", "company_register", "company_statement", "bank_account",
		"online_payment_account", "utility_account", "bank_statement", "tax_statement",
		"written_attestation", "digital_attestation", "postal_ver_transaction_log",
		"email_ver_transaction_log", "address_database"}
)

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
