package profile

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// internetx rule ids; each has an entry in data/internetx/ledger.yaml.
const (
	RuleInternetxVerificationNotify   = "internetx.verification.notify"
	RuleInternetxPollVerification     = "internetx.poll.verification"
	RuleInternetxTransferFoa3         = "internetx.transfer.foa3"
	RuleInternetxFeeNamespace         = "internetx.fee.namespace"
	RuleInternetxFeeCommands          = "internetx.fee.commands"
	RuleInternetxFeeCurrency          = "internetx.fee.currency"
	RuleInternetxFeeStandard          = "internetx.fee.standard"
	RuleInternetxFeePremium           = "internetx.fee.premium"
	RuleInternetxDomainrobotNamespace = "internetx.domainrobot.namespace"
	RuleInternetxDomainrobotStrict    = "internetx.domainrobot.strict"
	RuleInternetxContactVoice         = "internetx.contact.voice.required"
	RuleInternetxContactCC            = "internetx.contact.cc.format"
	RuleInternetxContactEmail         = "internetx.contact.email.format"
	RuleInternetxTransferExt          = "internetx.transfer.domaintransfer"
	RuleInternetxTransferNack         = "internetx.transfer.nackreason"
)

// internetxHooks holds the internetx behaviour: fee-1.0 checks and the domainrobot contact extension.
type internetxHooks struct{ baseHooks }

var (
	ccRe        = regexp.MustCompile(`^[A-Z]{2}$`)
	feeCommands = map[string]bool{"create": true, "renew": true, "transfer": true, "restore": true, "update": true, "delete": true, "custom": true}
)

// periodic reports whether a command's price scales with the period.
func periodic(cmd string) bool { return cmd == "create" || cmd == "renew" || cmd == "transfer" }

// feePeriod validates a fee period and returns its length in years (months round up).
func feePeriod(pd *command.FeePeriod) (int, bool) {
	if pd.Unit != "y" && pd.Unit != "m" {
		return 0, false
	}
	n, err := strconv.Atoi(pd.Value)
	if err != nil || n < 1 || n > 99 {
		return 0, false
	}
	if pd.Unit == "m" {
		return (n + 11) / 12, true
	}
	return n, true
}

// cents parses a validated "10.00" amount into integer cents.
func cents(s string) int {
	whole, frac, _ := strings.Cut(s, ".")
	w, _ := strconv.Atoi(whole) //nolint:errcheck // amount format is validated at load
	f, _ := strconv.Atoi(frac)  //nolint:errcheck // amount format is validated at load
	return w*100 + f
}

func money(c int) string {
	return strconv.Itoa(c/100) + "." + string(rune('0'+c%100/10)) + string(rune('0'+c%10))
}

func tldOf(name string) string {
	n := strings.ToLower(strings.TrimSuffix(name, "."))
	return n[strings.LastIndex(n, ".")+1:]
}

func (h internetxHooks) validateFee(p *Profile, fc *command.FeeCheck, cur string) *result.Spec {
	if fc.Currency != "" && fc.Currency != cur {
		return p.Reject(result.CodePolicyError, RuleInternetxFeeCurrency, fc.Currency, "only "+cur+" is offered")
	}
	if len(fc.Commands) == 0 {
		return p.Reject(result.CodeParamMissing, RuleInternetxFeeCommands, "fee:command", "fee:check needs at least one command")
	}
	for _, c := range fc.Commands {
		if !feeCommands[c.Name] {
			return p.Reject(result.CodeParamSyntax, RuleInternetxFeeCommands, c.Name, "command must be create, renew, transfer, restore, update, delete or custom")
		}
		if c.Period != nil {
			if _, ok := feePeriod(c.Period); !ok {
				return p.Reject(result.CodeParamSyntax, RuleInternetxFeeCommands, c.Period.Value, "period must be 1-99 y or m")
			}
		}
	}
	return nil
}

func (internetxHooks) DomainCheckExt(p *Profile, env Env, frame []byte, results []store.CheckResult) (string, *result.Spec) {
	if !env.CanEmit(command.NSFee) {
		return "", nil
	}
	var fc command.FeeCheck
	if err := command.DecodeExtension(frame, "check", command.NSFee, &fc); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return "", nil
		}
		return "", p.Reject(result.CodeSyntaxError, RuleInternetxFeeNamespace, "fee:check", "cannot decode fee:check")
	}
	tbl := p.Data().Fees
	if tbl == nil {
		return "", nil
	}
	if rej := (internetxHooks{}).validateFee(p, &fc, tbl.Currency); rej != nil {
		return "", rej
	}
	p.Fire(RuleInternetxFeeNamespace)
	tlds := map[string]bool{}
	prices := map[string]int{}
	for _, pr := range tbl.Prices {
		tlds[pr.TLD] = true
		prices[pr.TLD+"/"+pr.Command] = cents(pr.Amount)
	}
	var b strings.Builder
	b.WriteString(`<fee:chkData xmlns:fee="` + command.NSFee + `"><fee:currency>` + esc(tbl.Currency) + `</fee:currency>`)
	for _, r := range results {
		tld := tldOf(r.Name)
		if !tlds[tld] {
			b.WriteString(`<fee:cd avail="0"><fee:objID>` + esc(r.Name) + `</fee:objID><fee:reason>no fee data for TLD ` + esc(tld) + `</fee:reason></fee:cd>`)
			continue
		}
		premium := tbl.Premium != nil && strings.HasPrefix(strings.ToLower(r.Name), tbl.Premium.Prefix)
		b.WriteString(`<fee:cd avail="1"><fee:objID>` + esc(r.Name) + `</fee:objID>`)
		if premium {
			b.WriteString(`<fee:class>premium</fee:class>`)
		}
		for _, c := range fc.Commands {
			unit := prices[tld+"/"+c.Name]
			std := "1"
			if premium && periodic(c.Name) {
				unit = cents(tbl.Premium.Amount)
				std = "0"
				p.Fire(RuleInternetxFeePremium)
			} else if unit > 0 {
				p.Fire(RuleInternetxFeeStandard)
			}
			b.WriteString(`<fee:command name="` + c.Name + `" standard="` + std + `">`)
			total := unit
			if periodic(c.Name) {
				years, pdUnit, pdVal := 1, "y", "1"
				if c.Period != nil {
					years, _ = feePeriod(c.Period)
					pdUnit, pdVal = c.Period.Unit, c.Period.Value
				}
				total = unit * years
				b.WriteString(`<fee:period unit="` + pdUnit + `">` + pdVal + `</fee:period>`)
			}
			b.WriteString(`<fee:fee>` + money(total) + `</fee:fee></fee:command>`)
		}
		b.WriteString(`</fee:cd>`)
	}
	b.WriteString(`</fee:chkData>`)
	return b.String(), nil
}

// strict validates the optional domainrobot:contact/strict boolean.
func (internetxHooks) strict(p *Profile, frame []byte) *result.Spec {
	var c command.DomainrobotContact
	if err := command.DecodeExtension(frame, "contact", command.NSDomainrobot, &c); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return nil
		}
		return p.Reject(result.CodeSyntaxError, RuleInternetxDomainrobotNamespace, "domainrobot:contact", "cannot decode domainrobot:contact")
	}
	if c.Strict != nil {
		switch *c.Strict {
		case "true", "false", "1", "0":
		default:
			return p.Reject(result.CodeParamSyntax, RuleInternetxDomainrobotStrict, *c.Strict, "strict must be a boolean (true, false, 1 or 0)")
		}
	}
	p.Fire(RuleInternetxDomainrobotNamespace)
	return nil
}

func ccCheck(p *Profile, postal []store.PostalInfoInput) *result.Spec {
	for _, pi := range postal {
		if pi.Addr != nil && pi.Addr.CC != nil && !ccRe.MatchString(*pi.Addr.CC) {
			return p.Reject(result.CodePolicyError, RuleInternetxContactCC, *pi.Addr.CC, "cc must be two upper-case letters")
		}
	}
	p.Fire(RuleInternetxContactCC)
	return nil
}

func emailOK(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.Contains(domain, "@") {
		return false
	}
	i := strings.Index(domain, ".")
	return i > 0 && !strings.HasSuffix(domain, ".")
}

func emailCheck(p *Profile, email *string) *result.Spec {
	if email == nil {
		return nil
	}
	if !emailOK(*email) {
		return p.Reject(result.CodePolicyError, RuleInternetxContactEmail, *email, "email must look like local@domain.tld")
	}
	p.Fire(RuleInternetxContactEmail)
	return nil
}

func (h internetxHooks) PreContactCreate(p *Profile, _ Env, frame []byte, in *store.ContactCreate) *result.Spec {
	if rej := h.strict(p, frame); rej != nil {
		return rej
	}
	if in.Voice == nil || in.Voice.Number == "" {
		return p.Reject(result.CodeParamMissing, RuleInternetxContactVoice, "contact:voice", "voice is required")
	}
	p.Fire(RuleInternetxContactVoice)
	if rej := ccCheck(p, in.Postal); rej != nil {
		return rej
	}
	return emailCheck(p, in.Email)
}

func (h internetxHooks) PreContactUpdate(p *Profile, _ Env, frame []byte, in *store.ContactUpdate) *result.Spec {
	if rej := h.strict(p, frame); rej != nil {
		return rej
	}
	if in.Chg == nil {
		return nil
	}
	if in.Chg.Voice != nil && in.Chg.Voice.Clear {
		return p.Reject(result.CodePolicyError, RuleInternetxContactVoice, "contact:voice", "voice cannot be removed")
	}
	if rej := ccCheck(p, in.Chg.Postal); rej != nil {
		return rej
	}
	return emailCheck(p, in.Chg.Email)
}

const transferExtLocal = "domaintransfer"

// PreDomainTransfer reads the domainrobot payload of a transfer request (domaintransfer) or the reject reason
// (domain/nackReason). Referenced objects are not looked up here; the store skips what cannot be applied.
func (internetxHooks) PreDomainTransfer(p *Profile, _ Env, op string, frame []byte) (PreTransfer, *result.Spec) {
	switch op {
	case "request":
		return transferPayload(p, frame)
	case "reject":
		var d command.DomainrobotDomain
		if err := command.DecodeExtension(frame, "domain", command.NSDomainrobot, &d); err != nil {
			if errors.Is(err, command.ErrNoPayload) {
				return PreTransfer{}, nil
			}
			return PreTransfer{}, p.Reject(result.CodeSyntaxError, RuleInternetxTransferNack, "domainrobot:domain", "cannot decode domainrobot:domain")
		}
		if d.NackReason == nil {
			return PreTransfer{}, nil
		}
		n, err := strconv.Atoi(*d.NackReason)
		if err != nil || n < 1 || n > 6 {
			return PreTransfer{}, p.Reject(result.CodeParamSyntax, RuleInternetxTransferNack, *d.NackReason, "nackReason must be 1 to 6")
		}
		p.Fire(RuleInternetxTransferNack)
		return PreTransfer{NackReason: n}, nil
	}
	return PreTransfer{}, nil
}

func transferPayload(p *Profile, frame []byte) (PreTransfer, *result.Spec) {
	var t command.DomainrobotTransfer
	if err := command.DecodeExtension(frame, transferExtLocal, command.NSDomainrobot, &t); err != nil {
		if errors.Is(err, command.ErrNoPayload) {
			return PreTransfer{}, nil
		}
		return PreTransfer{}, p.Reject(result.CodeSyntaxError, RuleInternetxTransferExt, "domainrobot:domaintransfer", "cannot decode domainrobot:domaintransfer")
	}
	shape := func(v, why string) (PreTransfer, *result.Spec) {
		return PreTransfer{}, p.Reject(result.CodeSyntaxError, RuleInternetxTransferExt, v, why)
	}
	syntax := func(v, why string) (PreTransfer, *result.Spec) {
		return PreTransfer{}, p.Reject(result.CodeParamSyntax, RuleInternetxTransferExt, v, why)
	}
	switch {
	case t.Text != "":
		return shape(t.Text, "domaintransfer has character data where a child element is expected")
	case len(t.Extra) > 0:
		return shape(t.Extra[0].XMLName.Local, "unexpected element in domaintransfer; allowed: ns, registrant, contact, nsEntry")
	case len(t.NS) > 1:
		return shape("domainrobot:ns", "domaintransfer allows one ns")
	case len(t.Registrant) > 1:
		return shape("domainrobot:registrant", "domaintransfer allows one registrant")
	}
	ext := &store.TransferExt{NSEntry: t.NSEntry}
	if len(t.NS) == 1 {
		ns := t.NS[0]
		for _, h := range ns.HostObj {
			n, err := store.NormalizeName(h)
			if err != nil {
				return syntax(h, "invalid host name")
			}
			ext.NS = append(ext.NS, n)
		}
		for _, a := range ns.HostAttr {
			if _, err := store.NormalizeName(a.HostName); err != nil {
				return syntax(a.HostName, "invalid host name")
			}
			in := store.HostAttrInput{Name: a.HostName}
			for _, ad := range a.HostAddr {
				ip, err := netip.ParseAddr(ad.Value)
				if err != nil || (ad.IP == "v6") != ip.Is6() {
					return syntax(ad.Value, "invalid host address")
				}
				in.Addrs = append(in.Addrs, store.HostAddrInput{IP: ad.IP, Value: ad.Value})
			}
			ext.NSAttr = append(ext.NSAttr, in)
		}
		if len(ext.NS) > 0 && len(ext.NSAttr) > 0 {
			return syntax("domainrobot:ns", "hostObj and hostAttr cannot be mixed")
		}
	}
	if len(t.Registrant) == 1 {
		if l := len(t.Registrant[0]); l < 3 || l > 16 {
			return syntax(t.Registrant[0], "registrant must be 3 to 16 characters")
		}
		ext.Registrant = t.Registrant[0]
	}
	for _, c := range t.Contact {
		if c.Type != "admin" && c.Type != "billing" && c.Type != "tech" {
			return syntax(c.Type, "contact type must be admin, billing or tech")
		}
		if l := len(c.ID); l < 3 || l > 16 {
			return syntax(c.ID, "contact id must be 3 to 16 characters")
		}
		ext.Contacts = append(ext.Contacts, store.DomainContact{Type: c.Type, ID: c.ID})
	}
	for _, e := range t.NSEntry {
		if e == "" {
			return syntax("domainrobot:nsEntry", "nsEntry must not be empty")
		}
	}
	p.Fire(RuleInternetxTransferExt)
	return PreTransfer{Ext: ext}, nil
}

// CasePayload renders the domainrobot:caseVerificationNotify extension of a verification case poll message.
// The domain element lists deletionDate before deactivationDate, the order the schema requires.
func (internetxHooks) CasePayload(p *Profile, ev store.PollEventData) (store.PollPayload, bool) {
	switch ev.Class {
	case "verification_open", "verification_hold", "verification_close", "verification_delete":
	default:
		return store.PollPayload{}, false
	}
	p.Fire(RuleInternetxVerificationNotify)
	p.Fire(RuleInternetxPollVerification)
	const layout = "2006-01-02T15:04:05Z"
	var b strings.Builder
	b.WriteString(`<domainrobot:caseVerificationNotify xmlns:domainrobot="` + command.NSDomainrobot + `"><domainrobot:domain>`)
	b.WriteString(`<domainrobot:name>` + esc(ev.Domain) + `</domainrobot:name>`)
	if !ev.Delete.IsZero() {
		b.WriteString(`<domainrobot:deletionDate>` + ev.Delete.UTC().Format(layout) + `</domainrobot:deletionDate>`)
	}
	if !ev.Deactivate.IsZero() {
		b.WriteString(`<domainrobot:deactivationDate>` + ev.Deactivate.UTC().Format(layout) + `</domainrobot:deactivationDate>`)
	}
	b.WriteString(`</domainrobot:domain><domainrobot:providerName>EPP Mock</domainrobot:providerName></domainrobot:caseVerificationNotify>`)
	return store.PollPayload{Ext: b.String()}, true
}

// PollFormat renders the profile poll format: a transfer request gets domainrobot:foa3Notify, every other mapped
// class a minimal domainrobot:job. RFC resData is kept. Verification classes are left to CasePayload.
func (internetxHooks) PollFormat(p *Profile, ev store.PollEventData) (store.PollPayload, bool) {
	if p.data.PollFormat == nil || !slices.Contains(p.data.PollFormat.Mapped, ev.Class) {
		return store.PollPayload{}, false
	}
	const layout = "2006-01-02T15:04:05Z"
	if ev.Class == "domain_transfer" && ev.Transfer != nil && ev.Transfer.Status == store.TrPending {
		p.Fire(RuleInternetxTransferFoa3)
		var b strings.Builder
		b.WriteString(`<domainrobot:foa3Notify xmlns:domainrobot="` + command.NSDomainrobot + `">`)
		b.WriteString(`<domainrobot:domain>` + esc(ev.Transfer.Name) + `</domainrobot:domain>`)
		b.WriteString(`<domainrobot:providerName>EPP Mock</domainrobot:providerName>`)
		if !ev.Transfer.ReDate.IsZero() {
			b.WriteString(`<domainrobot:transferStart>` + ev.Transfer.ReDate.UTC().Format(layout) + `</domainrobot:transferStart>`)
		}
		b.WriteString(`<domainrobot:gainingRegistrar>` + esc(ev.Transfer.ReID) + `</domainrobot:gainingRegistrar></domainrobot:foa3Notify>`)
		return store.PollPayload{Ext: b.String()}, true
	}
	id := fmt.Sprintf("EVT-%s-%s-%d", ev.Class, ev.Domain, ev.At.Unix())
	return store.PollPayload{Ext: `<domainrobot:job xmlns:domainrobot="` + command.NSDomainrobot + `"><domainrobot:svTRID>` + esc(id) + `</domainrobot:svTRID></domainrobot:job>`}, true
}
