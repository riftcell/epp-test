package rrisim

import (
	"crypto/subtle"
	"strings"
)

// Session is the per-connection login state.
type Session struct {
	RegAcc   string
	LoggedIn bool
}

// HandleOptions carries per-frame fault signals from the socket layer.
type HandleOptions struct {
	Mismatch bool // fault engine signalled ActionMismatch for this frame
}

// Login authenticates the session. With no configured users any non-empty
// user name is accepted (open mode); otherwise the MD5 hex password must match.
func (r *Registry) Login(s *Session, fields map[string][]string) Response {
	ctid := Sanitize(fieldFirst(fields, "ctid"))
	fail := func(c Code) Response {
		s.LoggedIn = false
		return Response{Result: "failed", CTID: ctid, Messages: []Msg{c.Msg()}}
	}
	user := fieldFirst(fields, "user")
	if user == "" || strings.EqualFold(strings.TrimSpace(user), DenicSponsor) {
		return fail(CodeLoginFirst)
	}
	if len(r.cfg.Users) > 0 {
		want, ok := r.cfg.Users[user]
		got := strings.ToLower(fieldFirst(fields, "password"))
		if !ok || subtle.ConstantTimeCompare([]byte(strings.ToLower(want)), []byte(got)) != 1 {
			return fail(CodeLoginFirst)
		}
	}
	s.RegAcc = user
	s.LoggedIn = true
	return Response{Result: "success", CTID: ctid}
}

// Handle turns a parsed request into a response.
func (r *Registry) Handle(s *Session, fields map[string][]string, opt HandleOptions) Response {
	ctid := Sanitize(fieldFirst(fields, "ctid"))
	action := strings.ToUpper(fieldFirst(fields, "action"))
	if action == "" {
		return withCTID(Request{CTID: ctid}, Failure(CodeActionMissing))
	}
	switch action {
	case "LOGIN":
		return r.Login(s, fields)
	case "LOGOUT":
		s.LoggedIn = false
		return Response{Result: "success", CTID: ctid}
	}
	if !s.LoggedIn {
		return withCTID(Request{CTID: ctid}, Failure(CodeLoginFirst))
	}
	q := Request{Fields: fields, RegAcc: s.RegAcc, CTID: ctid}
	resp := r.route(q, action)
	if opt.Mismatch {
		resp = ApplyMismatch(action, resp)
	}
	return resp
}

func (r *Registry) route(q Request, action string) Response {
	unsupported := func() Response { return withCTID(q, Failure(CodeMockUnsupportedAction, action)) }
	if entityOf(q.Fields) == "contact" {
		switch action {
		case "CREATE":
			return r.ContactCreate(q)
		case "CHECK":
			return r.ContactCheck(q)
		case "INFO":
			return r.ContactInfo(q)
		case "UPDATE", "DELETE":
			return unsupported()
		}
	} else {
		switch action {
		case "CHECK":
			return r.DomainCheck(q)
		case "INFO":
			return r.DomainInfo(q)
		case "CREATE":
			return r.DomainCreate(q)
		case "UPDATE":
			return r.DomainUpdate(q)
		case "CHHOLDER":
			return r.DomainChHolder(q)
		case "DELETE":
			return r.DomainDelete(q)
		case "RESTORE":
			return r.DomainRestore(q)
		}
	}
	switch action {
	case "QUEUE-READ":
		return r.QueueRead(q)
	case "QUEUE-DELETE":
		return r.QueueDelete(q)
	case "CREATE-AUTHINFO1":
		return r.CreateAuthInfo1(q)
	case "CREATE-AUTHINFO2":
		return r.CreateAuthInfo2(q)
	case "TRANSIT":
		return r.DomainTransit(q)
	case "CHPROV":
		return r.DomainChProv(q)
	}
	return withCTID(q, Failure(CodeActionBad, Sanitize(action)))
}
