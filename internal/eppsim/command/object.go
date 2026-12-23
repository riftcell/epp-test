package command

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrNoPayload means the frame has no command/<op>/<object element> in the requested namespace.
var ErrNoPayload = errors.New("command: no object payload")

type payload interface{ normalise() }

// DecodeObject decodes the object element at depth 4 (epp/command/<op>/<obj:op>) whose local
// name equals op and whose namespace URI equals ns into dst. dst is a pointer to one of the
// payload types below; after decoding, its normalise() trims whitespace.
func DecodeObject(frame []byte, op, ns string, dst payload) error {
	dec := xml.NewDecoder(bytes.NewReader(frame))
	dec.Strict = true
	var stack []xml.Name
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return ErrNoPayload
		}
		if err != nil {
			return fmt.Errorf("command: decode %s: %w", op, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name)
			depth := len(stack)
			if depth > MaxDepth {
				return fmt.Errorf("command: decode %s: nesting exceeds %d", op, MaxDepth)
			}
			switch {
			case depth == 2 && t.Name.Local != "command":
				if err := dec.Skip(); err != nil {
					return fmt.Errorf("command: decode %s: %w", op, err)
				}
				stack = stack[:depth-1]
			case depth == 3 && t.Name.Local != op:
				if err := dec.Skip(); err != nil {
					return fmt.Errorf("command: decode %s: %w", op, err)
				}
				stack = stack[:depth-1]
			case depth == 4 && t.Name.Local == op && t.Name.Space == ns:
				if err := dec.DecodeElement(dst, &t); err != nil {
					return fmt.Errorf("command: decode %s: %w", op, err)
				}
				dst.normalise()
				return nil
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func trim(s *string) {
	*s = strings.TrimSpace(*s)
}

func trimPtr(s *string) {
	if s != nil {
		trim(s)
	}
}

// E164 is a phone number with an optional extension attribute.
type E164 struct {
	X      string `xml:"x,attr"`
	Number string `xml:",chardata"`
}

func (e *E164) normalise() {
	if e != nil {
		trim(&e.X)
		trim(&e.Number)
	}
}

// ContactAddr is a postal address.
type ContactAddr struct {
	Street []string `xml:"urn:ietf:params:xml:ns:contact-1.0 street"`
	City   *string  `xml:"urn:ietf:params:xml:ns:contact-1.0 city"`
	SP     *string  `xml:"urn:ietf:params:xml:ns:contact-1.0 sp"`
	PC     *string  `xml:"urn:ietf:params:xml:ns:contact-1.0 pc"`
	CC     *string  `xml:"urn:ietf:params:xml:ns:contact-1.0 cc"`
}

func (a *ContactAddr) normalise() {
	if a == nil {
		return
	}
	for i := range a.Street {
		trim(&a.Street[i])
	}
	trimPtr(a.City)
	trimPtr(a.SP)
	trimPtr(a.PC)
	trimPtr(a.CC)
}

// ContactPostalInfo is one postalInfo block.
type ContactPostalInfo struct {
	Type string       `xml:"type,attr"`
	Name *string      `xml:"urn:ietf:params:xml:ns:contact-1.0 name"`
	Org  *string      `xml:"urn:ietf:params:xml:ns:contact-1.0 org"`
	Addr *ContactAddr `xml:"urn:ietf:params:xml:ns:contact-1.0 addr"`
}

func (p *ContactPostalInfo) normalise() {
	trim(&p.Type)
	trimPtr(p.Name)
	trimPtr(p.Org)
	p.Addr.normalise()
}

func normalisePostal(ps []ContactPostalInfo) {
	for i := range ps {
		ps[i].normalise()
	}
}

// ContactAuthInfo carries an optional password.
type ContactAuthInfo struct {
	PW *string `xml:"urn:ietf:params:xml:ns:contact-1.0 pw"`
}

func (a *ContactAuthInfo) normalise() {
	if a != nil {
		trimPtr(a.PW)
	}
}

// DiscloseElement is one child of a disclose element.
type DiscloseElement struct {
	XMLName xml.Name
	Type    string `xml:"type,attr"`
}

// ContactDisclose is a disclose block.
type ContactDisclose struct {
	Flag     string            `xml:"flag,attr"`
	Elements []DiscloseElement `xml:",any"`
}

func (d *ContactDisclose) normalise() {
	if d == nil {
		return
	}
	trim(&d.Flag)
	for i := range d.Elements {
		trim(&d.Elements[i].Type)
	}
}

// ContactCreate is the contact:create payload.
type ContactCreate struct {
	ID         string              `xml:"urn:ietf:params:xml:ns:contact-1.0 id"`
	PostalInfo []ContactPostalInfo `xml:"urn:ietf:params:xml:ns:contact-1.0 postalInfo"`
	Voice      *E164               `xml:"urn:ietf:params:xml:ns:contact-1.0 voice"`
	Fax        *E164               `xml:"urn:ietf:params:xml:ns:contact-1.0 fax"`
	Email      *string             `xml:"urn:ietf:params:xml:ns:contact-1.0 email"`
	AuthInfo   *ContactAuthInfo    `xml:"urn:ietf:params:xml:ns:contact-1.0 authInfo"`
	Disclose   *ContactDisclose    `xml:"urn:ietf:params:xml:ns:contact-1.0 disclose"`
}

func (c *ContactCreate) normalise() {
	trim(&c.ID)
	normalisePostal(c.PostalInfo)
	c.Voice.normalise()
	c.Fax.normalise()
	trimPtr(c.Email)
	c.AuthInfo.normalise()
	c.Disclose.normalise()
}

// ContactInfo is the contact:info payload.
type ContactInfo struct {
	ID       string           `xml:"urn:ietf:params:xml:ns:contact-1.0 id"`
	AuthInfo *ContactAuthInfo `xml:"urn:ietf:params:xml:ns:contact-1.0 authInfo"`
}

func (c *ContactInfo) normalise() {
	trim(&c.ID)
	c.AuthInfo.normalise()
}

// ContactDelete is the contact:delete payload.
type ContactDelete struct {
	ID string `xml:"urn:ietf:params:xml:ns:contact-1.0 id"`
}

func (c *ContactDelete) normalise() { trim(&c.ID) }

// StatusValue is a status element with its s attribute.
type StatusValue struct {
	S string `xml:"s,attr"`
}

// ContactAddRem is a contact update add or rem block.
type ContactAddRem struct {
	Status []StatusValue `xml:"urn:ietf:params:xml:ns:contact-1.0 status"`
}

// ContactChg is a contact update chg block.
type ContactChg struct {
	PostalInfo []ContactPostalInfo `xml:"urn:ietf:params:xml:ns:contact-1.0 postalInfo"`
	Voice      *E164               `xml:"urn:ietf:params:xml:ns:contact-1.0 voice"`
	Fax        *E164               `xml:"urn:ietf:params:xml:ns:contact-1.0 fax"`
	Email      *string             `xml:"urn:ietf:params:xml:ns:contact-1.0 email"`
	AuthInfo   *ContactAuthInfo    `xml:"urn:ietf:params:xml:ns:contact-1.0 authInfo"`
	Disclose   *ContactDisclose    `xml:"urn:ietf:params:xml:ns:contact-1.0 disclose"`
}

// ContactUpdate is the contact:update payload.
type ContactUpdate struct {
	ID  string         `xml:"urn:ietf:params:xml:ns:contact-1.0 id"`
	Add *ContactAddRem `xml:"urn:ietf:params:xml:ns:contact-1.0 add"`
	Rem *ContactAddRem `xml:"urn:ietf:params:xml:ns:contact-1.0 rem"`
	Chg *ContactChg    `xml:"urn:ietf:params:xml:ns:contact-1.0 chg"`
}

func normaliseStatus(sv []StatusValue) {
	for i := range sv {
		trim(&sv[i].S)
	}
}

func (c *ContactUpdate) normalise() {
	trim(&c.ID)
	if c.Add != nil {
		normaliseStatus(c.Add.Status)
	}
	if c.Rem != nil {
		normaliseStatus(c.Rem.Status)
	}
	if g := c.Chg; g != nil {
		normalisePostal(g.PostalInfo)
		g.Voice.normalise()
		g.Fax.normalise()
		trimPtr(g.Email)
		g.AuthInfo.normalise()
		g.Disclose.normalise()
	}
}

// HostAddr is a host:addr element.
type HostAddr struct {
	IP    string `xml:"ip,attr"`
	Value string `xml:",chardata"`
}

func normaliseAddrs(as []HostAddr) {
	for i := range as {
		trim(&as[i].IP)
		trim(&as[i].Value)
	}
}

// HostCreate is the host:create payload.
type HostCreate struct {
	Name string     `xml:"urn:ietf:params:xml:ns:host-1.0 name"`
	Addr []HostAddr `xml:"urn:ietf:params:xml:ns:host-1.0 addr"`
}

func (h *HostCreate) normalise() {
	trim(&h.Name)
	normaliseAddrs(h.Addr)
}

// HostInfo is the host:info payload.
type HostInfo struct {
	Name string `xml:"urn:ietf:params:xml:ns:host-1.0 name"`
}

func (h *HostInfo) normalise() { trim(&h.Name) }

// HostDelete is the host:delete payload.
type HostDelete struct {
	Name string `xml:"urn:ietf:params:xml:ns:host-1.0 name"`
}

func (h *HostDelete) normalise() { trim(&h.Name) }

// HostAddRem is a host update add or rem block.
type HostAddRem struct {
	Addr   []HostAddr    `xml:"urn:ietf:params:xml:ns:host-1.0 addr"`
	Status []StatusValue `xml:"urn:ietf:params:xml:ns:host-1.0 status"`
}

// HostChg is a host update chg block.
type HostChg struct {
	Name *string `xml:"urn:ietf:params:xml:ns:host-1.0 name"`
}

// HostUpdate is the host:update payload.
type HostUpdate struct {
	Name string      `xml:"urn:ietf:params:xml:ns:host-1.0 name"`
	Add  *HostAddRem `xml:"urn:ietf:params:xml:ns:host-1.0 add"`
	Rem  *HostAddRem `xml:"urn:ietf:params:xml:ns:host-1.0 rem"`
	Chg  *HostChg    `xml:"urn:ietf:params:xml:ns:host-1.0 chg"`
}

func (h *HostUpdate) normalise() {
	trim(&h.Name)
	for _, ar := range []*HostAddRem{h.Add, h.Rem} {
		if ar != nil {
			normaliseAddrs(ar.Addr)
			normaliseStatus(ar.Status)
		}
	}
	if h.Chg != nil {
		trimPtr(h.Chg.Name)
	}
}

// DomainPeriod is a domain:period element.
type DomainPeriod struct {
	Unit  string `xml:"unit,attr"`
	Value string `xml:",chardata"`
}

// DomainAuthInfo carries an optional password.
type DomainAuthInfo struct {
	PW *string `xml:"urn:ietf:params:xml:ns:domain-1.0 pw"`
}

// DomainHostAddr is a domain:hostAddr element.
type DomainHostAddr struct {
	IP    string `xml:"ip,attr"`
	Value string `xml:",chardata"`
}

// DomainHostAttr is a domain:hostAttr element (inline nameserver); without hostAttr mode it gets 2102.
type DomainHostAttr struct {
	HostName string           `xml:"urn:ietf:params:xml:ns:domain-1.0 hostName"`
	HostAddr []DomainHostAddr `xml:"urn:ietf:params:xml:ns:domain-1.0 hostAddr"`
}

// DomainNS is a domain:ns element.
type DomainNS struct {
	HostObj  []string         `xml:"urn:ietf:params:xml:ns:domain-1.0 hostObj"`
	HostAttr []DomainHostAttr `xml:"urn:ietf:params:xml:ns:domain-1.0 hostAttr"`
}

func (n *DomainNS) normalise() {
	if n == nil {
		return
	}
	for i := range n.HostObj {
		trim(&n.HostObj[i])
	}
	for i := range n.HostAttr {
		trim(&n.HostAttr[i].HostName)
		for j := range n.HostAttr[i].HostAddr {
			trim(&n.HostAttr[i].HostAddr[j].IP)
			trim(&n.HostAttr[i].HostAddr[j].Value)
		}
	}
}

// DomainContactRef is a domain:contact element.
type DomainContactRef struct {
	Type string `xml:"type,attr"`
	ID   string `xml:",chardata"`
}

func normaliseContactRefs(cs []DomainContactRef) {
	for i := range cs {
		trim(&cs[i].Type)
		trim(&cs[i].ID)
	}
}

// DomainCreate is the domain:create payload.
type DomainCreate struct {
	Name       string             `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
	Period     *DomainPeriod      `xml:"urn:ietf:params:xml:ns:domain-1.0 period"`
	NS         *DomainNS          `xml:"urn:ietf:params:xml:ns:domain-1.0 ns"`
	Registrant *string            `xml:"urn:ietf:params:xml:ns:domain-1.0 registrant"`
	Contact    []DomainContactRef `xml:"urn:ietf:params:xml:ns:domain-1.0 contact"`
	AuthInfo   *DomainAuthInfo    `xml:"urn:ietf:params:xml:ns:domain-1.0 authInfo"`
}

func (d *DomainCreate) normalise() {
	trim(&d.Name)
	if d.Period != nil {
		trim(&d.Period.Unit)
		trim(&d.Period.Value)
	}
	d.NS.normalise()
	trimPtr(d.Registrant)
	normaliseContactRefs(d.Contact)
	if d.AuthInfo != nil {
		trimPtr(d.AuthInfo.PW)
	}
}

// DomainInfoName is the domain:info name element with its hosts attribute (RFC 5731 §3.1.2).
type DomainInfoName struct {
	Hosts string `xml:"hosts,attr"`
	Value string `xml:",chardata"`
}

// DomainInfo is the domain:info payload.
type DomainInfo struct {
	Name     DomainInfoName  `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
	AuthInfo *DomainAuthInfo `xml:"urn:ietf:params:xml:ns:domain-1.0 authInfo"`
}

func (d *DomainInfo) normalise() {
	trim(&d.Name.Value)
	trim(&d.Name.Hosts)
	if d.AuthInfo != nil {
		trimPtr(d.AuthInfo.PW)
	}
}

// DomainAddRem is a domain update add or rem block.
type DomainAddRem struct {
	NS      *DomainNS          `xml:"urn:ietf:params:xml:ns:domain-1.0 ns"`
	Contact []DomainContactRef `xml:"urn:ietf:params:xml:ns:domain-1.0 contact"`
	Status  []StatusValue      `xml:"urn:ietf:params:xml:ns:domain-1.0 status"`
}

// DomainChg is a domain update chg block.
type DomainChg struct {
	Registrant *string         `xml:"urn:ietf:params:xml:ns:domain-1.0 registrant"`
	AuthInfo   *DomainAuthInfo `xml:"urn:ietf:params:xml:ns:domain-1.0 authInfo"`
}

// DomainUpdate is the domain:update payload.
type DomainUpdate struct {
	Name string        `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
	Add  *DomainAddRem `xml:"urn:ietf:params:xml:ns:domain-1.0 add"`
	Rem  *DomainAddRem `xml:"urn:ietf:params:xml:ns:domain-1.0 rem"`
	Chg  *DomainChg    `xml:"urn:ietf:params:xml:ns:domain-1.0 chg"`
}

func (d *DomainUpdate) normalise() {
	trim(&d.Name)
	for _, ar := range []*DomainAddRem{d.Add, d.Rem} {
		if ar != nil {
			ar.NS.normalise()
			normaliseContactRefs(ar.Contact)
			normaliseStatus(ar.Status)
		}
	}
	if d.Chg != nil {
		trimPtr(d.Chg.Registrant)
		if d.Chg.AuthInfo != nil {
			trimPtr(d.Chg.AuthInfo.PW)
		}
	}
}

// DomainRenew is the domain:renew payload.
type DomainRenew struct {
	Name       string        `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
	CurExpDate string        `xml:"urn:ietf:params:xml:ns:domain-1.0 curExpDate"`
	Period     *DomainPeriod `xml:"urn:ietf:params:xml:ns:domain-1.0 period"`
}

func (d *DomainRenew) normalise() {
	trim(&d.Name)
	trim(&d.CurExpDate)
	if d.Period != nil {
		trim(&d.Period.Unit)
		trim(&d.Period.Value)
	}
}

// DomainDelete is the domain:delete payload.
type DomainDelete struct {
	Name string `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
}

func (d *DomainDelete) normalise() { trim(&d.Name) }

// ContactTransfer is the contact:transfer payload for every op (RFC 5733 §3.1.3, §3.2.4); no period.
type ContactTransfer struct {
	ID       string           `xml:"urn:ietf:params:xml:ns:contact-1.0 id"`
	AuthInfo *ContactAuthInfo `xml:"urn:ietf:params:xml:ns:contact-1.0 authInfo"`
}

func (c *ContactTransfer) normalise() {
	trim(&c.ID)
	c.AuthInfo.normalise()
}

// DomainTransfer is the domain:transfer payload for every op (RFC 5731 §3.1.3, §3.2.4).
type DomainTransfer struct {
	Name     string          `xml:"urn:ietf:params:xml:ns:domain-1.0 name"`
	Period   *DomainPeriod   `xml:"urn:ietf:params:xml:ns:domain-1.0 period"`
	AuthInfo *DomainAuthInfo `xml:"urn:ietf:params:xml:ns:domain-1.0 authInfo"`
}

func (d *DomainTransfer) normalise() {
	trim(&d.Name)
	if d.Period != nil {
		trim(&d.Period.Unit)
		trim(&d.Period.Value)
	}
	if d.AuthInfo != nil {
		trimPtr(d.AuthInfo.PW)
	}
}
