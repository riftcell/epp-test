package metrics

import "bytes"

// XSDMetric is the schema-failure counter series name.
const XSDMetric = "epp_mock_xsd_failures_total"

// EnableXSD registers the schema-failure series; it renders only after this call, so a server that
// never enabled schema checks exposes exactly the earlier series.
func (s *Set) EnableXSD() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.xsdOn = true
	s.mu.Unlock()
}

// Schema counts one schema failure. direction is request or response; outcome is warn, reject or
// logged. Anything else is ignored, so no client text can reach a label.
func (s *Set) Schema(direction, outcome string) {
	if s == nil {
		return
	}
	if direction != "request" && direction != "response" {
		return
	}
	if outcome != "warn" && outcome != "reject" && outcome != "logged" {
		return
	}
	s.mu.Lock()
	if s.xsd == nil {
		s.xsd = map[string]uint64{}
	}
	s.xsd[`direction="`+direction+`",outcome="`+outcome+`"`]++
	s.xsdOn = true
	s.mu.Unlock()
}

// XSDCount is one schema-failure series in a Snapshot.
type XSDCount struct {
	Direction, Outcome string
	N                  uint64
}

func (s *Set) renderXSD(b *bytes.Buffer) {
	if s == nil {
		return
	}
	s.mu.Lock()
	on := s.xsdOn
	vals := map[string]uint64{}
	for k, v := range s.xsd {
		vals[k] = v
	}
	s.mu.Unlock()
	if !on {
		return
	}
	header(b, XSDMetric, "Schema validation failures by direction and outcome", "counter")
	for _, d := range []string{"request", "response"} {
		for _, o := range []string{"warn", "reject", "logged"} {
			k := `direction="` + d + `",outcome="` + o + `"`
			sample(b, XSDMetric, k, num(vals[k]))
		}
	}
}
