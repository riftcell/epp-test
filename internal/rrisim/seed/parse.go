package seed

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Parse decodes and validates a seed. JSON input is accepted as YAML.
func Parse(source string, data []byte) (*Seed, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("%s: empty seed", source)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Seed
	if err := dec.Decode(&s); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty seed", source)
		}
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return &s, nil
}

// Marshal renders the seed as YAML.
func Marshal(s *Seed) ([]byte, error) {
	b, err := yaml.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("marshal seed: %w", err)
	}
	return b, nil
}

// Validate checks the seed and reports all problems together.
func (s *Seed) Validate() error {
	var errs []error
	if s.Version != Version {
		errs = append(errs, fmt.Errorf("unsupported seed version %d (want %d)", s.Version, Version))
	}
	for i, c := range s.Contacts {
		p := fmt.Sprintf("contacts[%d]", i)
		if c.Handle == "" {
			errs = append(errs, fmt.Errorf("%s: handle required", p))
		}
		if c.RegAcc == "" {
			errs = append(errs, fmt.Errorf("%s: regacc required", p))
		}
		switch strings.ToUpper(c.Type) {
		case "PERSON", "ORG", "REQUEST":
		default:
			errs = append(errs, fmt.Errorf("%s: type must be PERSON, ORG or REQUEST, got %q", p, c.Type))
		}
	}
	for i, d := range s.Domains {
		p := fmt.Sprintf("domains[%d]", i)
		if d.Name == "" {
			errs = append(errs, fmt.Errorf("%s: name required", p))
		}
		if d.RegAcc == "" {
			errs = append(errs, fmt.Errorf("%s: regacc required", p))
		}
		switch d.Status {
		case "", "connect":
		case "failed":
			if d.FailedDeadline.IsZero() {
				errs = append(errs, fmt.Errorf("%s: status failed needs failed_deadline", p))
			}
		case "redemptionPeriod":
			if d.RedemptionEnd.IsZero() {
				errs = append(errs, fmt.Errorf("%s: status redemptionPeriod needs redemption_end", p))
			}
			if d.DeletedBy == "" {
				errs = append(errs, fmt.Errorf("%s: status redemptionPeriod needs deleted_by", p))
			}
		default:
			errs = append(errs, fmt.Errorf("%s: status must be connect, failed or redemptionPeriod, got %q", p, d.Status))
		}
	}
	errs = append(errs, s.validateExtras()...)
	return errors.Join(errs...)
}

// queueTypes mirrors rrisim.QueueTypes (seed does not import the simulator).
var queueTypes = map[string]bool{
	"authinfo2delete": true, "authinfo2notify": true, "authinfoexpire": true,
	"chprovauthinfo": true, "domaindelete": true, "expire": true,
	"expirewarning": true, "contactdelete": true,
}

func (s *Seed) validateExtras() []error {
	var errs []error
	regaccs := make([]string, 0, len(s.Queues))
	for k := range s.Queues {
		regaccs = append(regaccs, k)
	}
	sort.Strings(regaccs)
	for _, ra := range regaccs {
		seen := map[string]bool{}
		for i, m := range s.Queues[ra] {
			p := fmt.Sprintf("queues[%s][%d]", ra, i)
			switch {
			case m.ID == "":
				errs = append(errs, fmt.Errorf("%s: id required", p))
			case seen[m.ID]:
				errs = append(errs, fmt.Errorf("%s: duplicate id %q", p, m.ID))
			}
			seen[m.ID] = true
			if !queueTypes[strings.ToLower(m.Type)] {
				errs = append(errs, fmt.Errorf("%s: unknown type %q", p, m.Type))
			}
			if m.Time.IsZero() {
				errs = append(errs, fmt.Errorf("%s: time (RFC3339) required", p))
			}
		}
	}
	for i, c := range s.Contacts {
		for j, v := range c.Verification {
			p := fmt.Sprintf("contacts[%d].verification[%d]", i, j)
			if len(v.VerifiedClaim) == 0 {
				errs = append(errs, fmt.Errorf("%s: verifiedclaim required", p))
			}
			for _, cl := range v.VerifiedClaim {
				switch strings.ToLower(cl) {
				case "email", "name", "address":
				default:
					errs = append(errs, fmt.Errorf("%s: verifiedclaim must be email, name or address, got %q", p, cl))
				}
			}
			switch v.VerificationResult {
			case "success", "failed":
			default:
				errs = append(errs, fmt.Errorf("%s: verificationresult must be success or failed, got %q", p, v.VerificationResult))
			}
			if v.VerificationReference == "" || v.VerificationEvidence == "" || v.VerificationMethod == "" {
				errs = append(errs, fmt.Errorf("%s: verificationreference, verificationevidence and verificationmethod required", p))
			} else {
				if !inList(VerificationEvidences, strings.ToLower(v.VerificationEvidence)) {
					errs = append(errs, fmt.Errorf("%s: unknown verificationevidence %q", p, v.VerificationEvidence))
				}
				if !inList(VerificationMethods, strings.ToLower(v.VerificationMethod)) {
					errs = append(errs, fmt.Errorf("%s: unknown verificationmethod %q", p, v.VerificationMethod))
				}
			}
			if v.VerificationTimestamp.IsZero() {
				errs = append(errs, fmt.Errorf("%s: verificationtimestamp (RFC3339) required", p))
			}
			if v.TrustFramework != "de_denic" {
				errs = append(errs, fmt.Errorf("%s: trustframework must be de_denic, got %q", p, v.TrustFramework))
			}
		}
	}
	return errs
}
