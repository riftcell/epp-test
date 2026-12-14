package profile

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// internetx rule ids; each has an entry in data/internetx/ledger.yaml.
const (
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
