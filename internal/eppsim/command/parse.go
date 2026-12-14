package command

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
)

// MaxDepth is the deepest element nesting accepted; real EPP frames use about 6-10 levels.
const MaxDepth = 64

// Guard is a structural-input verdict produced before any classification.
type Guard int

// Guard verdicts. Any value other than GuardNone means the frame must be
// rejected and carries no classification.
const (
	// GuardNone means the frame passed every structural guard.
	GuardNone Guard = iota
	// GuardDoctype means the frame contains a DOCTYPE or other directive.
	GuardDoctype
	// GuardProcInst means a processing instruction other than a leading xml declaration.
	GuardProcInst
	// GuardDepth means element nesting exceeded MaxDepth.
	GuardDepth
)

// String returns a short human-readable name for the verdict.
func (g Guard) String() string {
	switch g {
	case GuardNone:
		return "none"
	case GuardDoctype:
		return "doctype"
	case GuardProcInst:
		return "processing-instruction"
	case GuardDepth:
		return "depth"
	}
	return "unknown"
}

// MaxListEntries caps every list Parse collects (ExtNS, Login.ObjURIs, Login.ExtURIs).
// The frame-size cap already bounds memory; this is belt and braces.
const MaxListEntries = 64

// Login carries the fields of an RFC 5730 login command.
type Login struct {
	// ClID, PW, NewPW, Version and Lang are decoded and space-trimmed; "" when absent.
	ClID, PW, NewPW, Version, Lang string
	// ObjURIs is svcs/objURI in document order, at most MaxListEntries.
	ObjURIs []string
	// ExtURIs is svcs/svcExtension/extURI in document order, at most MaxListEntries.
	ExtURIs []string
}

// Result is the outcome of classifying one frame.
type Result struct {
	// Guard is the structural verdict; non-GuardNone excludes every other field.
	Guard Guard
	// Name is "domain:check".."host:transfer", "poll", "login", "logout", "hello", or "".
	Name string
	// Legacy marks a frame not classifiable by namespace URI; the caller uses v1.2.2 substring dispatch.
	Legacy bool
	// Targets is the number of direct check targets (domain/host name, contact id) when Name is "<obj>:check".
	Targets int
	// Names holds the decoded, space-trimmed text of each target in document order, not deduped.
	Names []string
	// ObjID is the decoded, space-trimmed primary identifier of a non-check object command: the first direct child of
	// the object element named TargetLocal(obj) in the object namespace (domain/host name, contact id). "" otherwise.
	ObjID string

	// Malformed marks an XML syntax error, no root element, or a root whose local name is not "epp"; it implies Legacy.
	Malformed bool
	// Op is the local name of the first element child of command ("check", "poll", "foo"); "" if none.
	Op string
	// ObjNS is the namespace of the first child of an object-op element (URI, or the raw prefix when unbound).
	ObjNS string
	// ClTRID is the decoded, space-trimmed text of command/clTRID; "" when absent or empty.
	ClTRID string
	// PollOp is the op attribute of the poll element.
	PollOp string
	// MsgID is the msgID attribute of the poll element.
	MsgID string
	// TransferOp is the op attribute of the transfer element (request, approve, reject, cancel, query); "" if absent.
	TransferOp string
	// ExtNS holds the deduped namespaces of the direct children of command/extension, in document order.
	ExtNS []string
	// Login is non-nil only when Name is "login".
	Login *Login
}

// Parse classifies frame in a single encoding/xml token walk. The whole frame
// is walked so guards see every token; callers already cap frame size.
func Parse(frame []byte) Result {
	dec := xml.NewDecoder(bytes.NewReader(frame))

	var (
		stack       []xml.Name
		seenContent bool
		op          string
		obj         string
		objSeen     bool
		inObj       bool
		hello       bool
		collecting  bool
		collected   strings.Builder
		targets     int
		names       []string
		objID       string
		objIDSet    bool

		rootLocal  string
		rootSeen   bool
		objNS      string
		clTRID     string
		clTRIDSet  bool
		pollOp     string
		transferOp string
		msgID      string
		extNS      []string
		lg         Login

		textActive bool
		textDepth  int
		textDst    func(string)
		textBuf    strings.Builder
	)
	startText := func(depth int, dst func(string)) {
		if textActive {
			return
		}
		textActive, textDepth, textDst = true, depth, dst
		textBuf.Reset()
	}
	appendCapped := func(list *[]string) func(string) {
		return func(v string) {
			if len(*list) < MaxListEntries {
				*list = append(*list, v)
			}
		}
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Malformed input always falls back to v1.2.2 behaviour (D-12).
			return Result{Legacy: true, Malformed: true}
		}

		switch t := tok.(type) {
		case xml.Directive:
			return Result{Guard: GuardDoctype}
		case xml.ProcInst:
			if t.Target != "xml" || seenContent {
				return Result{Guard: GuardProcInst}
			}
			seenContent = true
		case xml.StartElement:
			seenContent = true
			stack = append(stack, t.Name)
			depth := len(stack)
			if depth > MaxDepth {
				return Result{Guard: GuardDepth}
			}
			if depth == 1 {
				rootSeen, rootLocal = true, t.Name.Local
			}
			switch {
			case depth == 2 && t.Name.Local == "hello":
				hello = true
			case depth == 3 && stack[1].Local == "command" && op == "":
				op = t.Name.Local
			case depth == 4 && op != "" && stack[2].Local == op && isObjectOp(op) && !objSeen:
				objSeen = true
				obj = ObjectFromURI(t.Name.Space)
				objNS = t.Name.Space
				inObj = obj != ""
			case depth == 5 && inObj && op == "check" &&
				t.Name.Local == TargetLocal(obj) && t.Name.Space == objectURI(obj):
				targets++
				collecting = true
				collected.Reset()
			case depth == 5 && inObj && op != "check" && !objIDSet &&
				t.Name.Local == TargetLocal(obj) && t.Name.Space == objectURI(obj):
				objIDSet = true
				startText(depth, func(v string) { objID = v })
			}
			if depth >= 3 && stack[1].Local == "command" {
				switch {
				case depth == 3 && t.Name.Local == "poll" && op == "poll":
					for _, a := range t.Attr {
						switch a.Name.Local {
						case "op":
							pollOp = a.Value
						case "msgID":
							msgID = a.Value
						}
					}
				case depth == 3 && t.Name.Local == "transfer" && op == "transfer":
					for _, a := range t.Attr {
						if a.Name.Local == "op" {
							transferOp = a.Value
						}
					}
				case depth == 3 && t.Name.Local == "clTRID" && !clTRIDSet:
					clTRIDSet = true
					startText(depth, func(v string) { clTRID = v })
				case depth == 4 && stack[2].Local == "extension":
					if t.Name.Space != "" && len(extNS) < MaxListEntries && !slices.Contains(extNS, t.Name.Space) {
						extNS = append(extNS, t.Name.Space)
					}
				case stack[2].Local == "login":
					switch {
					case depth == 4 && t.Name.Local == "clID":
						startText(depth, func(v string) { lg.ClID = v })
					case depth == 4 && t.Name.Local == "pw":
						startText(depth, func(v string) { lg.PW = v })
					case depth == 4 && t.Name.Local == "newPW":
						startText(depth, func(v string) { lg.NewPW = v })
					case depth == 5 && stack[3].Local == "options" && t.Name.Local == "version":
						startText(depth, func(v string) { lg.Version = v })
					case depth == 5 && stack[3].Local == "options" && t.Name.Local == "lang":
						startText(depth, func(v string) { lg.Lang = v })
					case depth == 5 && stack[3].Local == "svcs" && t.Name.Local == "objURI":
						startText(depth, appendCapped(&lg.ObjURIs))
					case depth == 6 && stack[3].Local == "svcs" && stack[4].Local == "svcExtension" && t.Name.Local == "extURI":
						startText(depth, appendCapped(&lg.ExtURIs))
					}
				}
			}
		case xml.CharData:
			if collecting {
				collected.Write(t)
			}
			if textActive {
				textBuf.Write(t)
			}
			if len(bytes.TrimSpace(t)) > 0 {
				seenContent = true
			}
		case xml.EndElement:
			depth := len(stack)
			if textActive && depth == textDepth {
				textDst(strings.TrimSpace(textBuf.String()))
				textActive = false
			}
			if collecting && depth == 5 {
				names = append(names, strings.TrimSpace(collected.String()))
				collecting = false
			}
			if depth == 4 {
				inObj = false
			}
			if depth > 0 {
				stack = stack[:depth-1]
			}
		}
	}

	if !rootSeen || rootLocal != "epp" {
		return Result{Legacy: true, Malformed: true}
	}

	res := classify(op, obj, hello, targets, names)
	if res.Name != "" && !strings.HasSuffix(res.Name, ":check") {
		res.ObjID = objID
	}
	res.Op = op
	res.ObjNS = objNS
	res.ClTRID = clTRID
	res.PollOp = pollOp
	res.TransferOp = transferOp
	res.MsgID = msgID
	res.ExtNS = extNS
	if res.Name == "login" {
		res.Login = &lg
	}
	return res
}

// classify computes the stateless classification from the collected walk state.
func classify(op, obj string, hello bool, targets int, names []string) Result {
	switch op {
	case "login", "logout", "poll":
		return Result{Name: op}
	case "":
		if hello {
			return Result{Name: "hello"}
		}
		return Result{Legacy: true}
	}
	if !isObjectOp(op) || obj == "" {
		return Result{Legacy: true}
	}
	res := Result{Name: obj + ":" + op}
	if op == "check" {
		res.Targets = targets
		res.Names = names
	}
	return res
}
