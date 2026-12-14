package eppsim

import (
	"encoding/xml"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func esc(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

func fmtDate(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// chkData renders <P:chkData> with one <P:cd> per result, in result order; reason only when
// !Avail and Reason != "". Used for domain (target "name"), contact ("id") and host ("name").
func chkData(prefix, ns, target string, results []store.CheckResult) string {
	var b strings.Builder
	b.WriteString("<" + prefix + ":chkData xmlns:" + prefix + "=\"" + ns + "\">")
	for _, r := range results {
		avail := "0"
		if r.Avail {
			avail = "1"
		}
		b.WriteString("<" + prefix + ":cd><" + prefix + ":" + target + " avail=\"" + avail + "\">" + esc(r.Name) + "</" + prefix + ":" + target + ">")
		if !r.Avail && r.Reason != "" {
			b.WriteString("<" + prefix + ":reason>" + esc(r.Reason) + "</" + prefix + ":reason>")
		}
		b.WriteString("</" + prefix + ":cd>")
	}
	b.WriteString("</" + prefix + ":chkData>")
	return b.String()
}
