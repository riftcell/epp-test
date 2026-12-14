//go:build unit

package store

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func stressContact(id string) ContactCreate {
	return ContactCreate{
		ID:       id,
		Postal:   []PostalInfoInput{{Type: "int", Name: sp("Stress Holder"), Addr: &AddrInput{City: sp("Berlin"), CC: sp("DE")}}},
		Email:    sp("stress@example.com"),
		AuthInfo: sp("pw-" + id),
	}
}

// stressOK reports whether err is nil or an expected race outcome; inputs are well-formed, so other kinds are bugs.
func stressOK(err error) bool {
	if err == nil {
		return true
	}
	var se *Error
	if !errors.As(err, &se) {
		return false
	}
	//nolint:exhaustive // only the benign business-rule kinds are tolerated; everything else is a failure
	switch se.Kind {
	case KindExists, KindNotFound, KindNotSponsor, KindPolicy, KindAssociation, KindAuthInfo, KindProhibited, KindNotEligible, KindPendingTransfer, KindNotPending:
		return true
	}
	return false
}

func TestStressInvariants(t *testing.T) {
	const workers, iters = 12, 400
	const seed = uint64(20261210)
	t.Logf("stress seed %d", seed)
	r := newReg(t, Options{DeleteGrace: 2 * time.Hour, MaxObjects: 0, TransferWindow: time.Hour, MaxQueue: 64})
	for i := range 6 {
		_, err := r.CreateContact("reg-a", stressContact(fmt.Sprintf("ct%d", i)))
		require.NoError(t, err)
		_, err = r.CreateHost("reg-a", HostCreate{Name: fmt.Sprintf("ns%d.ext.net", i)})
		require.NoError(t, err)
	}

	registrars := []string{"reg-a", "reg-b", "reg-c"}
	types := []string{"admin", "billing", "tech"}
	domStatuses := []string{"clientUpdateProhibited", "clientHold"}
	var wg sync.WaitGroup
	var okMu sync.Mutex
	okOps := map[string]int{}
	for g := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(seed, uint64(g)))
			clID := registrars[g%3]
			pick := func(prefix, suffix string) string { return fmt.Sprintf("%s%d%s", prefix, rng.IntN(8), suffix) }
			dom := func() string { return pick("d", ".example") }
			ctc := func() string { return pick("ct", "") }
			ext := func() string { return pick("ns", ".ext.net") }
			sub := func() string { return "ns." + dom() }
			anyHost := func() string {
				if rng.IntN(5) == 0 {
					return sub()
				}
				return ext()
			}
			uniq := func(n int) []string {
				seen := map[string]bool{}
				var out []string
				for len(out) < n {
					h := anyHost()
					if !seen[h] {
						seen[h] = true
						out = append(out, h)
					}
				}
				return out
			}
			for range iters {
				var op string
				var err error
				switch k := rng.IntN(100); {
				case k < 2:
					op = "advance"
					r.clock.Advance(30 * time.Minute)
				case k < 14:
					op = "CreateDomain"
					name := dom()
					in := DomainCreate{Name: name, Registrant: ctc(), Period: "1", AuthInfo: "pw-" + name}
					seen := map[DomainContact]bool{}
					for range rng.IntN(3) {
						dc := DomainContact{Type: types[rng.IntN(3)], ID: ctc()}
						if !seen[dc] {
							seen[dc] = true
							in.Contacts = append(in.Contacts, dc)
						}
					}
					in.NS = uniq([]int{0, 2, 3}[rng.IntN(3)])
					_, err = r.CreateDomain(clID, in)
				case k < 26:
					op = "UpdateDomain"
					in := DomainUpdate{Name: dom()}
					switch rng.IntN(4) {
					case 0:
						in.AddNS = uniq(1 + rng.IntN(2))
					case 1:
						in.RemNS = uniq(1)
					case 2:
						s := domStatuses[rng.IntN(2)]
						if rng.IntN(2) == 0 {
							in.AddStatus = []string{s}
						} else {
							in.RemStatus = []string{s}
						}
					default:
						c := ctc()
						in.Registrant = &c
					}
					_, err = r.UpdateDomain(clID, in)
				case k < 34:
					op = "RenewDomain"
					name := dom()
					var v DomainView
					v, _, err = r.InfoDomain(clID, name, nil, "")
					if err == nil {
						_, err = r.RenewDomain(clID, DomainRenew{Name: name, CurExpDate: v.ExDate.Format("2006-01-02"), Period: "1", PeriodUnit: "y"})
					}
				case k < 42:
					op = "DeleteDomain"
					_, err = r.DeleteDomain(clID, dom())
				case k < 47:
					op = "SetServerStatus"
					err = r.SetServerStatus(dom(), ServerStatuses[rng.IntN(len(ServerStatuses))])
				case k < 52:
					op = "ClearServerStatus"
					err = r.ClearServerStatus(dom(), ServerStatuses[rng.IntN(len(ServerStatuses))])
				case k < 58:
					op = "CreateContact"
					_, err = r.CreateContact(clID, stressContact(ctc()))
				case k < 63:
					op = "DeleteContact"
					err = r.DeleteContact(clID, ctc())
				case k < 67:
					op = "UpdateContact"
					in := ContactUpdate{ID: ctc()}
					if rng.IntN(2) == 0 {
						in.AddStatus = []string{"clientDeleteProhibited"}
					} else {
						in.RemStatus = []string{"clientDeleteProhibited"}
					}
					_, err = r.UpdateContact(clID, in)
				case k < 73:
					op = "CreateHost"
					in := HostCreate{Name: ext()}
					if rng.IntN(3) == 0 {
						in = HostCreate{Name: sub(), Addrs: []HostAddrInput{{IP: "v4", Value: "192.0.2.1"}}}
					}
					_, err = r.CreateHost(clID, in)
				case k < 80:
					op = "UpdateHost"
					addr := []HostAddrInput{{IP: "v4", Value: fmt.Sprintf("192.0.2.%d", 1+rng.IntN(4))}}
					if rng.IntN(2) == 0 {
						in := HostUpdate{Name: ext()}
						nn := ext()
						in.NewName = &nn
						_, err = r.UpdateHost(clID, in)
					} else {
						in := HostUpdate{Name: sub()}
						switch rng.IntN(3) {
						case 0:
							in.AddAddrs = addr
						case 1:
							in.RemAddrs = addr
						default:
							nn := sub()
							in.NewName = &nn
						}
						_, err = r.UpdateHost(clID, in)
					}
				case k < 85:
					op = "DeleteHost"
					_, _ = r.InfoHost(anyHost())
					err = r.DeleteHost(clID, anyHost())
				case k < 88:
					op = "InfoDomain"
					_, _, err = r.InfoDomain(clID, dom(), nil, "all")
				case k < 89:
					op = "InfoContact"
					_, _, err = r.InfoContact(clID, ctc(), nil)
				case k < 90:
					op = "InfoHost"
					_, err = r.InfoHost(anyHost())
				case k < 92:
					op = "TransferRequest"
					d := dom()
					pw := "pw-" + d
					_, err = r.TransferRequest(clID, DomainTransferReq{Name: d, AuthInfo: &pw})
				case k < 93:
					op = "TransferApprove"
					_, err = r.TransferApprove(clID, dom())
				case k < 94:
					op = "TransferReject"
					_, err = r.TransferReject(clID, dom())
				case k < 95:
					op = "TransferCancel"
					_, err = r.TransferCancel(clID, dom())
				case k < 96:
					op = "TransferQuery"
					_, err = r.TransferQuery(clID, dom())
				case k < 97:
					op = "PollReq"
					_, _, _ = r.PollReq(clID)
				case k < 99:
					op = "PollAck"
					id := strconv.Itoa(1 + rng.IntN(500))
					if m, _, ok := r.PollReq(clID); ok && rng.IntN(4) != 0 {
						id = m.MsgID()
					}
					_, err = r.PollAck(clID, id)
				default:
					op = "CheckDomains"
					r.CheckDomains([]string{dom(), dom()})
				}
				if !stressOK(err) {
					t.Errorf("worker %d op %s: unexpected %v", g, op, err)
				}
				if err == nil {
					okMu.Lock()
					okOps[op]++
					okMu.Unlock()
				}
			}
		}()
	}

	var (
		mu       sync.Mutex
		firstErr error
		done     = make(chan struct{})
		checkWG  sync.WaitGroup
	)
	checkWG.Add(1)
	go func() {
		defer checkWG.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := r.CheckInvariants(); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	close(done)
	checkWG.Wait()

	okMu.Lock()
	t.Logf("successful ops: %v", okOps)
	require.Positive(t, okOps["CreateDomain"], "workload never created a domain")
	require.Positive(t, okOps["UpdateDomain"], "workload never updated a domain")
	require.Positive(t, okOps["TransferApprove"]+okOps["TransferRequest"], "workload never transferred a domain")
	okMu.Unlock()

	mu.Lock()
	require.NoError(t, firstErr, "invariant violated during the run")
	mu.Unlock()
	require.NoError(t, r.CheckInvariants())

	r.clock.Advance(3 * time.Hour)
	r.CheckDomains([]string{"d0.example"})
	require.NoError(t, r.CheckInvariants())
	r.mu.RLock()
	for name, d := range r.domains {
		require.Zero(t, d.DeleteAt, "domain %s still pendingDelete after purge", name)
	}
	r.mu.RUnlock()
}

// stressDSPool is a fixed pool of valid SHA-256 DS records (digestType 2, 64 hex chars).
func stressDSPool() []DSInput {
	pool := make([]DSInput, 5)
	for i := range pool {
		pool[i] = DSInput{
			KeyTag:     strconv.Itoa(1000 + i),
			Alg:        "13",
			DigestType: "2",
			Digest:     fmt.Sprintf("%064X", uint64(i+1)*0x1111),
		}
	}
	return pool
}

func TestStressInvariantsDNSSECAndRGP(t *testing.T) {
	const workers, iters = 12, 400
	const seed = uint64(20261211)
	t.Logf("stress seed %d", seed)
	r := newReg(t, Options{
		RGP: true, RGPRedemption: 2 * time.Hour, RGPPendingDelete: time.Hour, RGPPendingRestore: 30 * time.Minute,
		MaxDSRecords: 3, TransferWindow: time.Hour, MaxQueue: 64,
	})
	for i := range 6 {
		_, err := r.CreateContact("reg-a", stressContact(fmt.Sprintf("ct%d", i)))
		require.NoError(t, err)
		_, err = r.CreateHost("reg-a", HostCreate{Name: fmt.Sprintf("ns%d.ext.net", i)})
		require.NoError(t, err)
	}
	pool := stressDSPool()
	registrars := []string{"reg-a", "reg-b", "reg-c"}

	var wg sync.WaitGroup
	var okMu sync.Mutex
	okOps := map[string]int{}
	for g := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(seed, uint64(g)))
			clID := registrars[g%3]
			dom := func() string { return fmt.Sprintf("d%d.example", rng.IntN(6)) }
			ctc := func() string { return fmt.Sprintf("ct%d", rng.IntN(6)) }
			ds := func() DSInput { return pool[rng.IntN(len(pool))] }
			for range iters {
				var op string
				var err error
				switch k := rng.IntN(100); {
				case k < 4:
					op = "advance"
					r.clock.Advance(20 * time.Minute)
				case k < 18:
					op = "CreateDomain"
					name := dom()
					in := DomainCreate{Name: name, Registrant: ctc(), Period: "1", AuthInfo: "pw-" + name}
					seen := map[string]bool{}
					for range rng.IntN(3) {
						d := ds()
						if !seen[d.KeyTag] {
							seen[d.KeyTag] = true
							in.DS = append(in.DS, d)
						}
					}
					if len(in.DS) > 0 && rng.IntN(2) == 0 {
						in.MaxSigLife = sp(strconv.Itoa(1 + rng.IntN(86400)))
					}
					_, err = r.CreateDomain(clID, in)
				case k < 36:
					op = "UpdateDomain"
					in := DomainUpdate{Name: dom()}
					switch rng.IntN(4) {
					case 0:
						in.SecDNS = &DSChange{Add: []DSInput{ds()}}
					case 1:
						in.SecDNS = &DSChange{Rem: []DSInput{ds()}}
					case 2:
						in.SecDNS = &DSChange{RemAll: true}
					default:
						in.SecDNS = &DSChange{MaxSigLife: sp("3600")}
					}
					_, err = r.UpdateDomain(clID, in)
				case k < 48:
					op = "DeleteDomain"
					_, err = r.DeleteDomain(clID, dom())
				case k < 58:
					op = "RestoreRequest"
					_, err = r.RestoreRequest(clID, dom())
				case k < 68:
					op = "RestoreReport"
					_, err = r.RestoreReport(clID, dom())
				case k < 78:
					op = "InfoDomain"
					_, _, err = r.InfoDomain(clID, dom(), nil, "all")
				case k < 84:
					op = "CheckDomains"
					r.CheckDomains([]string{dom(), dom()})
				case k < 90:
					op = "TransferRequest"
					d := dom()
					pw := "pw-" + d
					_, err = r.TransferRequest(clID, DomainTransferReq{Name: d, AuthInfo: &pw})
				default:
					op = "CreateContact"
					_, err = r.CreateContact(clID, stressContact(ctc()))
				}
				if !stressOK(err) {
					t.Errorf("worker %d op %s: unexpected %v", g, op, err)
				}
				if err == nil {
					okMu.Lock()
					okOps[op]++
					okMu.Unlock()
				}
			}
		}()
	}

	var (
		mu       sync.Mutex
		firstErr error
		done     = make(chan struct{})
		checkWG  sync.WaitGroup
	)
	checkWG.Add(1)
	go func() {
		defer checkWG.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := r.CheckInvariants(); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	close(done)
	checkWG.Wait()

	okMu.Lock()
	t.Logf("successful ops: %v", okOps)
	for _, op := range []string{"DeleteDomain", "RestoreRequest", "RestoreReport", "UpdateDomain"} {
		require.Positive(t, okOps[op], "workload never succeeded at %s", op)
	}
	okMu.Unlock()

	mu.Lock()
	require.NoError(t, firstErr, "invariant violated during the run")
	mu.Unlock()
	require.NoError(t, r.CheckInvariants())

	// Past redemption + pendingDelete every unrestored domain is purged; the lazy hook fires on the next command.
	r.clock.Advance(4 * time.Hour)
	r.CheckDomains([]string{"d0.example"})
	require.NoError(t, r.CheckInvariants())
	for _, d := range r.Snapshot().Domains {
		require.Nil(t, d.RGP, "domain %s still has RGP state after the full lifecycle", d.Name)
	}
}
