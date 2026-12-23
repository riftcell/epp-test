package eppxsd

import (
	"fmt"
	"io/fs"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/cB-Sigma/xsd"
)

const (
	nsEPP = "urn:ietf:params:xml:ns:epp-1.0"

	maxFrameBytes    = 4 << 20
	maxFrameElems    = 20000
	maxFrameAttrs    = 20000
	redactedValue    = "<redacted>"
	notWellFormedMsg = "not well-formed XML"
)

// secretNames are element/attribute local names whose values must never reach Issue.Reason.
var secretNames = map[string]bool{
	"pw": true, "newPW": true, "authInfo": true, "pwAuthInfo": true, "null": true, "roid": true,
}

// commandVerbs are the epp command children that carry an object-mapping payload.
var commandVerbs = map[string]bool{
	"check": true, "info": true, "create": true, "delete": true, "renew": true, "transfer": true, "update": true,
}

var quotedRE = regexp.MustCompile(`"[^"]*"`)

// backend is the cB-Sigma/xsd implementation of Validator.
type backend struct {
	schema   *xsd.Schema
	loadedNS map[string]bool
	nsList   []string
	warnings []string

	// Warn receives the one-time per-namespace skip notice.
	Warn   func(string)
	warned sync.Map
}

func defaultWarn(msg string) { log.Print(msg) }

// newBackend loads the embedded bundle. Nothing here touches the network:
// LoadOptions.Fetch is never set.
func newBackend() (*backend, error) {
	return newBackendFrom(bundleFS(), bundleRoots)
}

// newBackendFrom loads the given root documents from fsys.
func newBackendFrom(fsys fs.FS, roots []string) (*backend, error) {
	s, err := xsd.LoadFiles(fsys, roots...)
	if err != nil {
		return nil, fmt.Errorf("eppxsd: load schemas: %w", err)
	}
	b := &backend{schema: s, loadedNS: map[string]bool{}, Warn: defaultWarn}
	for _, r := range roots {
		ns, err := targetNamespace(fsys, r)
		if err != nil {
			return nil, fmt.Errorf("eppxsd: read targetNamespace of %s: %w", r, err)
		}
		if ns != "" && !b.loadedNS[ns] {
			b.loadedNS[ns] = true
			b.nsList = append(b.nsList, ns)
		}
	}
	sort.Strings(b.nsList)
	for _, w := range s.LoadWarnings() {
		b.warnings = append(b.warnings, w.String())
	}
	return b, nil
}

// Namespaces returns the targetNamespaces loaded.
func (b *backend) Namespaces() []string { return append([]string(nil), b.nsList...) }

// LoadWarnings returns the expected loader warnings (unresolved imports of the two internetx documents).
func (b *backend) LoadWarnings() []string { return append([]string(nil), b.warnings...) }

// Validate checks one EPP frame. Elements in namespaces without a loaded schema are
// pruned (and reported in Result.Skipped); known namespaces stay strict.
func (b *backend) Validate(frame []byte, dir Direction) Result {
	if len(frame) > maxFrameBytes {
		return Result{Issues: []Issue{{Direction: dir, Reason: "frame exceeds the size limit", Raw: fmt.Sprintf("%d bytes", len(frame))}}}
	}
	root, err := buildTree(frame, maxFrameElems)
	if err != nil {
		reason := "frame exceeds a structural limit"
		if isNotWellFormed(err) {
			reason = notWellFormedMsg
		}
		return Result{Issues: []Issue{{Direction: dir, Reason: reason, Raw: err.Error()}}}
	}
	var res Result
	if dir == DirRequest || dir == DirResponse {
		if is := checkDirection(root, dir); is != nil {
			return Result{Issues: []Issue{*is}}
		}
	}
	skipped := map[string]bool{}
	if allSkipped := b.prune(root, skipped); allSkipped {
		res.Skipped = sortedKeys(skipped)
		b.warnSkipped(res.Skipped)
		return res
	}
	errs := b.schema.ValidateTree(root, xsd.Options{Limits: xsd.Limits{MaxElements: maxFrameElems, MaxAttrs: maxFrameAttrs}})
	for _, e := range errs {
		if e.Kind == xsd.IssueLeadingSpace {
			continue
		}
		res.Issues = append(res.Issues, mapIssue(e, dir))
	}
	res.Skipped = sortedKeys(skipped)
	b.warnSkipped(res.Skipped)
	return res
}

func (b *backend) warnSkipped(nss []string) {
	if b.Warn == nil {
		return
	}
	for _, ns := range nss {
		if _, loaded := b.warned.LoadOrStore(ns, true); !loaded {
			b.Warn(fmt.Sprintf("xsd: no schema for namespace %s, skipping its elements (warned once)", ns))
		}
	}
}

// checkDirection refuses a response-shaped frame in the request direction and the reverse.
func checkDirection(root *xsd.Element, dir Direction) *Issue {
	if root.Space != nsEPP || root.Local != "epp" {
		return nil // the schema reports the wrong root
	}
	for _, c := range root.Children {
		if c.Space != nsEPP {
			continue
		}
		okReq := c.Local == "command" || c.Local == "hello"
		okResp := c.Local == "response" || c.Local == "greeting"
		if (dir == DirRequest && okResp) || (dir == DirResponse && okReq) {
			return &Issue{Direction: dir, Namespace: c.Space, Element: c.Local, Line: c.Line, Path: "/epp/" + c.Local,
				Reason: "frame is not a " + string(dir), Raw: "epp/" + c.Local + " in the " + string(dir) + " direction"}
		}
	}
	return nil
}

// prune removes children in unknown namespaces from the places EPP allows foreign content.
// It reports true when a command payload consisted only of unknown namespaces (nothing left
// to validate against a loaded schema).
func (b *backend) prune(root *xsd.Element, skipped map[string]bool) bool {
	if root.Space != nsEPP || root.Local != "epp" {
		return false
	}
	for _, top := range root.Children {
		if top.Space != nsEPP {
			continue
		}
		switch top.Local {
		case "command":
			for _, c := range top.Children {
				if c.Space != nsEPP {
					continue
				}
				switch {
				case c.Local == "extension":
					b.pruneChildren(top, c, skipped)
				case commandVerbs[c.Local]:
					had := len(c.Children)
					b.pruneKeep(c, skipped)
					if had > 0 && len(c.Children) == 0 {
						return true
					}
				}
			}
		case "response":
			for _, c := range top.Children {
				if c.Space == nsEPP && (c.Local == "extension" || c.Local == "resData") {
					b.pruneChildren(top, c, skipped)
				}
			}
		}
	}
	return false
}

// pruneChildren removes unknown-namespace children of el and, when el is left empty, el itself from parent.
func (b *backend) pruneChildren(parent, el *xsd.Element, skipped map[string]bool) {
	had := len(el.Children)
	b.pruneKeep(el, skipped)
	if had > 0 && len(el.Children) == 0 {
		kept := parent.Children[:0]
		for _, c := range parent.Children {
			if c != el {
				kept = append(kept, c)
			}
		}
		parent.Children = kept
	}
}

func (b *backend) pruneKeep(el *xsd.Element, skipped map[string]bool) {
	kept := el.Children[:0:0]
	for _, c := range el.Children {
		if b.loadedNS[c.Space] {
			kept = append(kept, c)
			continue
		}
		skipped[c.Space] = true
	}
	el.Children = kept
}

func sortedKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// mapIssue converts a library issue, redacting quoted values for secret elements in Reason.
func mapIssue(e xsd.Issue, dir Direction) Issue {
	is := Issue{Direction: dir, Line: e.Line, Path: e.Path, Raw: e.String()}
	if e.Elem != nil {
		is.Element, is.Namespace = e.Elem.Local, e.Elem.Space
	}
	if is.Element == "" {
		is.Element = lastSegment(e.Path)
	}
	reason := e.Msg
	if secretNames[is.Element] || secretNames[e.Attr] || secretNames[lastSegment(e.Path)] || pathHasSecret(e.Path) {
		if e.Value != "" {
			reason = strings.ReplaceAll(reason, e.Value, redactedValue)
		}
		reason = quotedRE.ReplaceAllString(reason, `"`+redactedValue+`"`)
	}
	is.Reason = reason
	return is
}

func pathHasSecret(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if i := strings.LastIndex(seg, ":"); i >= 0 {
			seg = seg[i+1:]
		}
		if i := strings.IndexByte(seg, '['); i >= 0 {
			seg = seg[:i]
		}
		if seg == "pw" || seg == "newPW" || seg == "pwAuthInfo" {
			return true
		}
	}
	return false
}

var (
	bundleOnce sync.Once
	bundleVal  Validator
	errBundle  error
)

// Bundle returns the validator for the embedded schemas, built once and safe for concurrent use.
func Bundle() (Validator, error) {
	bundleOnce.Do(func() {
		b, err := newBackend()
		if err != nil {
			errBundle = err
			return
		}
		bundleVal = b
	})
	return bundleVal, errBundle
}

// BundleLoadWarnings returns the expected loader warnings of the embedded bundle.
func BundleLoadWarnings() []string {
	v, err := Bundle()
	if err != nil {
		return nil
	}
	b, ok := v.(*backend)
	if !ok {
		return nil
	}
	return b.LoadWarnings()
}
