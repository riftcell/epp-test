package command

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// NSNicatDomain is the nic.at at-ext-domain-1.0 namespace: the domain delete extension and the domain:withdraw
// payload. Not advertised in the nicat greeting; accepted through an identity ext_alias.
const NSNicatDomain = "http://www.nic.at/xsd/at-ext-domain-1.0"

// NSNicatEPP is the nic.at at-ext-epp-1.0 namespace of the withdraw command wrapper.
const NSNicatEPP = "http://www.nic.at/xsd/at-ext-epp-1.0"

// NicatDomainDelete is <at-ext-domain:delete>. ScheduleDate is a pointer so a missing scheduledate element
// (nil) differs from an empty one.
type NicatDomainDelete struct {
	ScheduleDate *string `xml:"scheduledate"`
}

func (d *NicatDomainDelete) normalise() { trimPtr(d.ScheduleDate) }

// NicatWithdraw is the decoded withdraw frame: epp/extension/command(at-ext-epp-1.0)/withdraw/domain:withdraw.
// Name and ZD are nil when the element is absent; ZD holds the value attribute of domain:zd.
type NicatWithdraw struct {
	Name   *string
	ZD     *string
	ClTRID string
}

// DecodeNicatWithdraw walks the withdraw frame, which the core parser does not collect (the command element
// sits below extension, not below epp). ErrNoPayload when the frame is not a nic.at withdraw. DOCTYPE and
// nesting beyond MaxDepth are errors.
func DecodeNicatWithdraw(frame []byte) (NicatWithdraw, error) {
	var out NicatWithdraw
	dec := xml.NewDecoder(bytes.NewReader(frame))
	dec.Strict = true
	var stack []xml.Name
	found := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, fmt.Errorf("command: decode withdraw: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return out, errors.New("command: decode withdraw: DOCTYPE is not allowed")
		case xml.StartElement:
			stack = append(stack, t.Name)
			depth := len(stack)
			if depth > MaxDepth {
				return out, fmt.Errorf("command: decode withdraw: nesting exceeds %d", MaxDepth)
			}
			local := func(i int) string { return stack[i].Local }
			switch {
			case depth == 2 && local(1) != "extension",
				depth == 3 && (local(2) != "command" || t.Name.Space != NSNicatEPP):
				if err := dec.Skip(); err != nil {
					return out, fmt.Errorf("command: decode withdraw: %w", err)
				}
				stack = stack[:depth-1]
			case depth == 4 && local(3) == "clTRID" && t.Name.Space == NSNicatEPP:
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return out, fmt.Errorf("command: decode withdraw: %w", err)
				}
				out.ClTRID = strings.TrimSpace(v)
				stack = stack[:depth-1]
			case depth == 5 && local(3) == "withdraw" && local(4) == "withdraw" && t.Name.Space == NSNicatDomain:
				found = true
			case depth == 6 && found && local(5) == "name":
				var v string
				if err := dec.DecodeElement(&v, &t); err != nil {
					return out, fmt.Errorf("command: decode withdraw: %w", err)
				}
				v = strings.TrimSpace(v)
				out.Name = &v
				stack = stack[:depth-1]
			case depth == 6 && found && local(5) == "zd":
				v := ""
				for _, a := range t.Attr {
					if a.Name.Local == "value" {
						v = strings.TrimSpace(a.Value)
					}
				}
				out.ZD = &v
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if !found {
		return out, ErrNoPayload
	}
	return out, nil
}
