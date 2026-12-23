//go:build unit

package eppxsd

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goldenRoot = "../eppsim/testdata"

// goldenClass says how a golden file is checked. Every .golden file must appear in goldenClasses; a new file that
// is not listed fails the test (unclassified), so a new transcript cannot silently bypass validation.
type goldenClass int

const (
	// classClientGenerated: S lines and C lines are all validated. C lines were produced by the real client builders.
	classClientGenerated goldenClass = iota
	// classServerOnly: S lines are validated; C lines are hand-written input and are counted as skipped.
	classServerOnly
	// classFaultInjected: frames are deliberately malformed, mismatched or hand-written invalid input, so nothing is
	// validated. Listed explicitly with the reason.
	classFaultInjected
	// classNotFrames: not a frame transcript (state dump).
	classNotFrames
)

var goldenClasses = map[string]goldenClass{
	// testdata/golden: hand-written driver frames (eppsim golden_transcript_test.go), real server replies.
	"golden/greeting.golden":                  classServerOnly,
	"golden/hello.golden":                     classServerOnly,
	"golden/login_logout.golden":              classServerOnly,
	"golden/login_no_cltrid.golden":           classServerOnly,
	"golden/domain_check_single.golden":       classServerOnly,
	"golden/domain_check_multi.golden":        classServerOnly,
	"golden/domain_check_empty.golden":        classServerOnly,
	"golden/domain_check_escaped.golden":      classServerOnly,
	"golden/domain_ops.golden":                classServerOnly,
	"golden/contact_ops.golden":               classServerOnly,
	"golden/host_ops.golden":                  classServerOnly,
	"golden/poll.golden":                      classServerOnly,
	"golden/no_cltrid.golden":                 classServerOnly,
	"golden/cltrid_escaping.golden":           classServerOnly,
	"golden/login_always.golden":              classServerOnly,
	"golden/login_flap.golden":                classServerOnly,
	"golden/login_hang.golden":                classServerOnly,
	"golden/login_disconnect.golden":          classServerOnly,
	"golden/disconnect_after_2.golden":        classServerOnly,
	"golden/disconnect_pre_greeting.golden":   classServerOnly,
	"golden/disconnect_post_greeting.golden":  classServerOnly,
	"golden/per_op_delay.golden":              classServerOnly,
	"golden/per_op_disconnect.golden":         classServerOnly,
	"golden/response_delay_global.golden":     classServerOnly,
	"golden/unknown_command.golden":           classFaultInjected, // unknown command element has no schema
	"golden/undeclared_prefix.golden":         classFaultInjected, // request deliberately not namespace-well-formed
	"golden/prefixed_epp_root.golden":         classServerOnly,
	"golden/malformed_legacy.golden":          classFaultInjected,
	"golden/malformed_garbage.golden":         classFaultInjected,
	"golden/malformed_invalid_xml.golden":     classFaultInjected,
	"golden/malformed_length_overflow.golden": classFaultInjected,
	"golden/oversize_frame.golden":            classFaultInjected,
	"golden/mismatch_domain_create.golden":    classFaultInjected, // mismatch fault swaps in a wrong-namespace reply on purpose
	"golden/mismatch_contact_create.golden":   classFaultInjected,
	"golden/mismatch_no_template.golden":      classFaultInjected,
	"golden/per_op_mismatch.golden":           classFaultInjected,

	// testdata/compat
	"compat/v1.3.0-stateful-eurid.golden":                    classServerOnly,
	"compat/v1.3.0-stateful-generic.golden":                  classServerOnly,
	"compat/v1.3.0-stateful-internetx.golden":                classServerOnly,
	"compat/v1.3.0-stateful-nicat.golden":                    classServerOnly,
	"compat/v1.4.0-forward-hostattr-eurid.golden":            classServerOnly,
	"compat/v1.4.0-forward-hostattr-generic.golden":          classServerOnly,
	"compat/v1.4.0-forward-hostattr-internetx.golden":        classServerOnly,
	"compat/v1.4.0-forward-hostattr-nicat.golden":            classServerOnly,
	"compat/v1.4.0-forward-transfer-window-eurid.golden":     classClientGenerated,
	"compat/v1.4.0-forward-transfer-window-generic.golden":   classClientGenerated,
	"compat/v1.4.0-forward-transfer-window-internetx.golden": classClientGenerated,
	"compat/v1.4.0-forward-transfer-window-nicat.golden":     classClientGenerated,
	"compat/v1.5.0-phase31-eurid-events.golden":              classClientGenerated,
	"compat/v1.5.0-phase31-poll-req.golden":                  classClientGenerated,
	"compat/v1.5.0-phase31-state.golden":                     classNotFrames,
	"compat/v1.5.0-phase31-svtrid.golden":                    classClientGenerated,
	"compat/v1.5.0-phase32-eurid-delete.golden":              classClientGenerated,
	"compat/v1.5.0-phase32-eurid-expiry.golden":              classClientGenerated,
	"compat/v1.5.0-phase32-info-profiles.golden":             classClientGenerated,
	"compat/v1.5.0-phase33-contact.golden":                   classClientGenerated,
	"compat/v1.5.0-phase33-delete-advance.golden":            classClientGenerated,
	"compat/v1.5.0-phase33-hostattr-off.golden":              classServerOnly,
	"compat/v1.5.0-phase33-restore-greeting.golden":          classClientGenerated,
	"compat/v1.5.0-phase33-transfer.golden":                  classClientGenerated,
	"compat/v1.5.0-phase33-withdraw-frame.golden":            classServerOnly,
	"compat/v1.5.0-phase34-poll-format-profile.golden":       classClientGenerated,
	"compat/v1.5.0-phase34-poll-format-unset.golden":         classClientGenerated,
	"compat/v1.5.0-phase37-schema-fixes.golden":              classServerOnly,
	"compat/v1.5.0-transfer-window-eager-settle.golden":      classClientGenerated,
}

var (
	placeholderRe = regexp.MustCompile(`<[A-Z]{1,8}>`)
	frameStartRe  = regexp.MustCompile(`<\?xml|<epp[ >:]|<[a-z]+:epp[ >]`)
)

// fillPlaceholders replaces the normalisation tokens the goldens use with values that are valid for any field.
func fillPlaceholders(s string) string {
	return placeholderRe.ReplaceAllStringFunc(s, func(m string) string {
		switch m {
		case "<TIME>":
			return "2026-01-01T00:00:00Z"
		case "<N>":
			return "1"
		}
		return m
	})
}

type goldenFrame struct {
	file string
	line int
	dir  Direction
	xml  string
}

// extractFrames pulls the XML frames out of a golden file. Three line shapes exist: `S "<quoted>"` / `C "<quoted>"`,
// `>> [reg] <xml>` / `<< <xml>`, and bare `<xml` continuation lines (server frames).
func extractFrames(t *testing.T, file string, data []byte) []goldenFrame {
	t.Helper()
	var out []goldenFrame
	for i, ln := range strings.Split(string(data), "\n") {
		var dir Direction
		var body string
		switch {
		case strings.HasPrefix(ln, `S "`), strings.HasPrefix(ln, `C "`):
			dir = DirResponse
			if ln[0] == 'C' {
				dir = DirRequest
			}
			u, err := strconv.Unquote(ln[2:])
			if err != nil {
				continue // <short header=...> and similar fault lines
			}
			body = u
		case strings.HasPrefix(ln, ">> "), strings.HasPrefix(ln, "<< "):
			dir = DirResponse
			if ln[0] == '>' {
				dir = DirRequest
			}
			loc := frameStartRe.FindStringIndex(ln)
			if loc == nil {
				continue
			}
			body = ln[loc[0]:]
		case strings.HasPrefix(ln, "<?xml"):
			dir, body = DirResponse, ln
		default:
			continue
		}
		out = append(out, goldenFrame{file: file, line: i + 1, dir: dir, xml: fillPlaceholders(body)})
	}
	return out
}

func listGoldens(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, sub := range []string{"golden", "compat"} {
		m, err := filepath.Glob(filepath.Join(goldenRoot, sub, "*.golden"))
		require.NoError(t, err)
		for _, p := range m {
			files = append(files, sub+"/"+filepath.Base(p))
		}
	}
	sort.Strings(files)
	return files
}

func TestGoldenTranscriptsValidate(t *testing.T) {
	v := mustBundle(t)
	files := listGoldens(t)
	require.NotEmpty(t, files)

	for _, f := range files {
		if _, ok := goldenClasses[f]; !ok {
			t.Errorf("unclassified golden file %s: add it to goldenClasses in golden_sweep_test.go", f)
		}
	}
	for f := range goldenClasses {
		_, err := os.Stat(filepath.Join(goldenRoot, f))
		assert.NoError(t, err, "goldenClasses lists a file that does not exist: %s", f)
	}

	var checked, skippedInput, skippedFault int
	for _, f := range files {
		class, ok := goldenClasses[f]
		if !ok || class == classNotFrames {
			continue
		}
		data, err := os.ReadFile(filepath.Join(goldenRoot, f))
		require.NoError(t, err)
		lastReqInvalid := false
		for _, fr := range extractFrames(t, f, data) {
			if fr.dir == DirRequest && class == classServerOnly {
				// Hand-written input may itself break the schema (missing authInfo, short clTRID); the reply to
				// such a request can echo that data, so it is not a mock defect.
				lastReqInvalid = !v.Validate([]byte(fr.xml), DirRequest).OK()
			}
			if fr.dir == DirResponse && class == classServerOnly && lastReqInvalid {
				skippedInput++
				lastReqInvalid = false
				continue
			}
			switch {
			case class == classFaultInjected:
				skippedFault++
				continue
			case fr.dir == DirRequest && class == classServerOnly:
				skippedInput++
				continue
			}
			checked++
			res := v.Validate([]byte(fr.xml), fr.dir)
			for _, is := range res.Issues {
				t.Errorf("%s:%d (%s) %s: %s", fr.file, fr.line, fr.dir, is.Path, is.Reason)
			}
			for _, ns := range res.Skipped {
				// A typo in a core namespace (DEBT-19 class) shows up as a skipped namespace; only
				// registry-specific extension namespaces may legitimately have no schema.
				assert.False(t, strings.HasPrefix(ns, "urn:ietf:params:xml:ns:"),
					"%s:%d core namespace %s has no schema (typo?)", fr.file, fr.line, ns)
			}
		}
	}
	require.NotZero(t, checked)
	t.Logf("validated %d frames; skipped (hand-written input) %d; skipped (fault injected) %d", checked, skippedInput, skippedFault)
}

// TestGoldenTranscriptsValidateDetectsBadNamespace seeds a DEBT-19 class regression: a core object namespace typo
// and a wrong epp namespace must be reported invalid, not skipped silently.
func TestGoldenTranscriptsValidateDetectsBadNamespace(t *testing.T) {
	v := mustBundle(t)
	good := `<?xml version="1.0" encoding="UTF-8" standalone="no"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>ok</msg></result><resData><domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd><domain:name avail="1">a.example</domain:name></domain:cd></domain:chkData></resData><trID><svTRID>mock-1</svTRID></trID></response></epp>`
	require.True(t, v.Validate([]byte(good), DirResponse).OK(), "baseline frame must be valid")

	badEPP := strings.Replace(good, "epp-1.0", "epp-1.00", 1)
	res := v.Validate([]byte(badEPP), DirResponse)
	assert.False(t, res.OK() && len(res.Skipped) == 0, "epp namespace typo must not pass silently")

	badDom := strings.Replace(good, "domain-1.0", "domain-1.00", 1)
	res = v.Validate([]byte(badDom), DirResponse)
	assert.False(t, res.OK() && len(res.Skipped) == 0, "domain namespace typo must not pass silently")
	require.NotEmpty(t, res.Skipped)
	assert.True(t, strings.HasPrefix(res.Skipped[0], "urn:ietf:params:xml:ns:"), "sweep relies on core-prefix skip detection")

	badChild := strings.Replace(good, `<domain:cd>`, `<domain:cx>`, 1)
	badChild = strings.Replace(badChild, `</domain:cd>`, `</domain:cx>`, 1)
	assert.False(t, v.Validate([]byte(badChild), DirResponse).OK(), "unknown core element must be invalid")
}
