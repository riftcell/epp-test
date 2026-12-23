package rrisim

import "strings"

// Msg is one rendered message line; Text is final and already sanitised.
type Msg struct {
	Code Code
	Text string
}

// KV is one key/value response field.
type KV struct{ Key, Value string }

// Block is a "[Header]" section with its fields.
type Block struct {
	Header string
	Fields []KV
}

// Response is a structured RRI KV response.
type Response struct {
	Result   string // "success" or "failed"
	CTID     string
	Messages []Msg
	Fields   []KV
	Blocks   []Block
}

// Failure builds a failed response with a single message.
func Failure(c Code, extra ...string) Response {
	return Response{Result: "failed", Messages: []Msg{c.Msg(extra...)}}
}

// Succeeded reports whether the result is success.
func (r Response) Succeeded() bool { return r.Result == "success" }

// Sanitize replaces control characters (below 0x20 and 0x7f) with a space so
// echoed values cannot inject lines.
func Sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// Render encodes the response; stid is omitted when empty.
func (r Response) Render(stid string) []byte {
	var b strings.Builder
	line := func(k, v string) {
		b.WriteString(Sanitize(k))
		b.WriteString(": ")
		b.WriteString(Sanitize(v))
		b.WriteByte('\n')
	}
	line("RESULT", r.Result)
	if stid != "" {
		line("STID", stid)
	}
	if r.CTID != "" {
		line("CTID", r.CTID)
	}
	for _, m := range r.Messages {
		line(m.Code.Key, m.Code.ID+" "+m.Text)
	}
	if len(r.Fields) > 0 || len(r.Blocks) > 0 {
		b.WriteByte('\n')
		for _, f := range r.Fields {
			line(f.Key, f.Value)
		}
		for _, bl := range r.Blocks {
			b.WriteString("\n[" + Sanitize(bl.Header) + "]\n")
			for _, f := range bl.Fields {
				line(f.Key, f.Value)
			}
		}
	}
	return []byte(b.String())
}
