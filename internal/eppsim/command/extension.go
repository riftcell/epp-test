package command

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// DecodeExtension decodes the element at depth 4 (epp/command/extension/<ext:local>) whose local name is local and
// whose namespace URI is ns into dst. ErrNoPayload when absent. Same token loop and guards as DecodeObject.
func DecodeExtension(frame []byte, local, ns string, dst payload) error {
	return DecodeExtensionAny(frame, local, []string{ns}, dst)
}

// DecodeExtensionAny is DecodeExtension matching any namespace in nss.
func DecodeExtensionAny(frame []byte, local string, nss []string, dst payload) error {
	dec := xml.NewDecoder(bytes.NewReader(frame))
	dec.Strict = true
	var stack []xml.Name
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return ErrNoPayload
		}
		if err != nil {
			return fmt.Errorf("command: decode extension %s: %w", local, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name)
			depth := len(stack)
			if depth > MaxDepth {
				return fmt.Errorf("command: decode extension %s: nesting exceeds %d", local, MaxDepth)
			}
			switch {
			case depth == 2 && t.Name.Local != "command":
				if err := dec.Skip(); err != nil {
					return fmt.Errorf("command: decode extension %s: %w", local, err)
				}
				stack = stack[:depth-1]
			case depth == 3 && t.Name.Local != "extension":
				if err := dec.Skip(); err != nil {
					return fmt.Errorf("command: decode extension %s: %w", local, err)
				}
				stack = stack[:depth-1]
			case depth == 4 && t.Name.Local == local && slices.Contains(nss, t.Name.Space):
				if err := dec.DecodeElement(dst, &t); err != nil {
					return fmt.Errorf("command: decode extension %s: %w", local, err)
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

// SecDNSKeyData records only the presence of a keyData element (keyData is 2102, D-13).
type SecDNSKeyData struct {
	Inner string `xml:",innerxml"`
}

// SecDNSDSData is one secDNS:dsData element. Numeric fields arrive as strings.
type SecDNSDSData struct {
	KeyTag     string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 keyTag"`
	Alg        string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 alg"`
	DigestType string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 digestType"`
	Digest     string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 digest"`
	KeyData    *SecDNSKeyData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 keyData"`
}

// SecDNSCreate is the secDNS:create payload.
type SecDNSCreate struct {
	MaxSigLife *string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 maxSigLife"`
	DSData     []SecDNSDSData  `xml:"urn:ietf:params:xml:ns:secDNS-1.1 dsData"`
	KeyData    []SecDNSKeyData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 keyData"`
}

// SecDNSRem is the secDNS:update rem block.
type SecDNSRem struct {
	All     *string         `xml:"urn:ietf:params:xml:ns:secDNS-1.1 all"`
	DSData  []SecDNSDSData  `xml:"urn:ietf:params:xml:ns:secDNS-1.1 dsData"`
	KeyData []SecDNSKeyData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 keyData"`
}

// SecDNSAdd is the secDNS:update add block.
type SecDNSAdd struct {
	DSData  []SecDNSDSData  `xml:"urn:ietf:params:xml:ns:secDNS-1.1 dsData"`
	KeyData []SecDNSKeyData `xml:"urn:ietf:params:xml:ns:secDNS-1.1 keyData"`
}

// SecDNSChg is the secDNS:update chg block.
type SecDNSChg struct {
	MaxSigLife *string `xml:"urn:ietf:params:xml:ns:secDNS-1.1 maxSigLife"`
}

// SecDNSUpdate is the secDNS:update payload.
type SecDNSUpdate struct {
	Urgent string     `xml:"urgent,attr"`
	Rem    *SecDNSRem `xml:"urn:ietf:params:xml:ns:secDNS-1.1 rem"`
	Add    *SecDNSAdd `xml:"urn:ietf:params:xml:ns:secDNS-1.1 add"`
	Chg    *SecDNSChg `xml:"urn:ietf:params:xml:ns:secDNS-1.1 chg"`
}

func anyEmbeddedKeyData(ds []SecDNSDSData) bool {
	for i := range ds {
		if ds[i].KeyData != nil {
			return true
		}
	}
	return false
}

func hasKeyData(kd []SecDNSKeyData, ds []SecDNSDSData) bool {
	return len(kd) > 0 || anyEmbeddedKeyData(ds)
}

// HasKeyData reports any top-level or embedded keyData.
func (c *SecDNSCreate) HasKeyData() bool { return hasKeyData(c.KeyData, c.DSData) }

// HasKeyData reports any top-level or embedded keyData in rem or add.
func (u *SecDNSUpdate) HasKeyData() bool {
	if u.Rem != nil && hasKeyData(u.Rem.KeyData, u.Rem.DSData) {
		return true
	}
	return u.Add != nil && hasKeyData(u.Add.KeyData, u.Add.DSData)
}

func normaliseDS(ds []SecDNSDSData) {
	for i := range ds {
		trim(&ds[i].KeyTag)
		trim(&ds[i].Alg)
		trim(&ds[i].DigestType)
		trim(&ds[i].Digest)
	}
}

func (c *SecDNSCreate) normalise() {
	trimPtr(c.MaxSigLife)
	normaliseDS(c.DSData)
}

func (u *SecDNSUpdate) normalise() {
	trim(&u.Urgent)
	if u.Rem != nil {
		trimPtr(u.Rem.All)
		normaliseDS(u.Rem.DSData)
	}
	if u.Add != nil {
		normaliseDS(u.Add.DSData)
	}
	if u.Chg != nil {
		trimPtr(u.Chg.MaxSigLife)
	}
}

// RGPMixed is mixed content (preData, postData, other); the inner markup is kept.
type RGPMixed struct {
	Inner string `xml:",innerxml"`
}

// RGPStatement is one rgp:statement.
type RGPStatement struct {
	Lang string `xml:"lang,attr"`
	Text string `xml:",chardata"`
}

// RGPReport is the rgp:report element.
type RGPReport struct {
	PreData   *RGPMixed      `xml:"urn:ietf:params:xml:ns:rgp-1.0 preData"`
	PostData  *RGPMixed      `xml:"urn:ietf:params:xml:ns:rgp-1.0 postData"`
	DelTime   *string        `xml:"urn:ietf:params:xml:ns:rgp-1.0 delTime"`
	ResTime   *string        `xml:"urn:ietf:params:xml:ns:rgp-1.0 resTime"`
	ResReason *string        `xml:"urn:ietf:params:xml:ns:rgp-1.0 resReason"`
	Statement []RGPStatement `xml:"urn:ietf:params:xml:ns:rgp-1.0 statement"`
	Other     *RGPMixed      `xml:"urn:ietf:params:xml:ns:rgp-1.0 other"`
}

// RGPRestore is the rgp:restore element.
type RGPRestore struct {
	Op     string     `xml:"op,attr"`
	Report *RGPReport `xml:"urn:ietf:params:xml:ns:rgp-1.0 report"`
}

// RGPUpdate is the rgp:update payload.
type RGPUpdate struct {
	Restore *RGPRestore `xml:"urn:ietf:params:xml:ns:rgp-1.0 restore"`
}

func (m *RGPMixed) normalise() {
	if m != nil {
		trim(&m.Inner)
	}
}

func (u *RGPUpdate) normalise() {
	r := u.Restore
	if r == nil {
		return
	}
	trim(&r.Op)
	rp := r.Report
	if rp == nil {
		return
	}
	rp.PreData.normalise()
	rp.PostData.normalise()
	rp.Other.normalise()
	trimPtr(rp.DelTime)
	trimPtr(rp.ResTime)
	trimPtr(rp.ResReason)
	for i := range rp.Statement {
		trim(&rp.Statement[i].Lang)
		rp.Statement[i].Text = strings.TrimSpace(rp.Statement[i].Text)
	}
}
