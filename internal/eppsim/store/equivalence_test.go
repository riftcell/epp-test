//go:build unit

package store

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// equivScenario builds a deterministic registry: 12 domains created at varied times and terms, two pending
// transfers, two RGP deletes in flight. Same inputs -> identical registries.
func equivScenario(t *testing.T, mode ExDateMode) *Registry {
	t.Helper()
	r := newReg(t, Options{
		RGP: true, Grace: true, ExDateMode: mode, TransferWindow: 5 * day, DeleteGrace: 3 * day, Seed: 3, Stream: 1, PollEvents: PollAll,
	})
	mustRegistrant(t, r, "regc1")
	rng := rand.New(rand.NewSource(42))
	periods := []struct{ p, u string }{{"1", "y"}, {"2", "y"}, {"12", "m"}, {"1", "y"}, {"18", "m"}, {"1", "y"}}
	for i := 0; i < 12; i++ {
		r.clock.Advance(time.Duration(1+rng.Intn(12)) * time.Hour)
		pp := periods[i%len(periods)]
		_, err := r.CreateDomain("reg-a", DomainCreate{
			Name: fmt.Sprintf("d%02d.com", i), Registrant: "regc1", AuthInfo: "pw", Period: pp.p, PeriodUnit: pp.u,
		})
		require.NoError(t, err)
	}
	r.clock.Advance(6 * day) // add grace lapsed, so deletes enter RGP
	for _, n := range []string{"d00.com", "d01.com"} {
		pending, err := r.DeleteDomain("reg-a", n)
		require.NoError(t, err)
		require.True(t, pending)
	}
	for _, n := range []string{"d05.com", "d07.com"} {
		pw := "pw"
		_, err := r.TransferRequest("reg-b", DomainTransferReq{Name: n, AuthInfo: &pw})
		require.NoError(t, err)
	}
	require.NoError(t, r.CheckInvariants())
	return r
}

// partition splits total into random steps of 1h..90d summing exactly to total.
func partition(rng *rand.Rand, total time.Duration) []time.Duration {
	var out []time.Duration
	for total > 0 {
		span := int64(90*24 - 1)
		step := time.Duration(1+rng.Int63n(span)) * time.Hour
		if step > total {
			step = total
		}
		out = append(out, step)
		total -= step
	}
	return out
}

func TestLifecycleEquivalence(t *testing.T) {
	for _, mode := range []ExDateMode{ExDateAutoRenew, ExDateExpire} {
		t.Run(string(mode), func(t *testing.T) {
			for seed := int64(0); seed < 25; seed++ {
				steps := partition(rand.New(rand.NewSource(seed)), 400*day)
				a := equivScenario(t, mode)
				a.clock.Advance(400 * day)
				a.Settle()
				b := equivScenario(t, mode)
				for _, s := range steps {
					b.clock.Advance(s)
					b.Settle()
				}
				require.Equal(t, a.clock.Now(), b.clock.Now())
				assert.Equal(t, a.Snapshot(), b.Snapshot(), "seed %d (%d steps)", seed, len(steps))
				require.NoError(t, a.CheckInvariants())
				require.NoError(t, b.CheckInvariants())
			}
		})
	}
}

func TestLifecycleEventTimes(t *testing.T) {
	r := equivScenario(t, ExDateAutoRenew)
	before := r.domains["d03.com"].ExDate
	r.clock.Advance(400 * day)
	r.Settle()
	d := r.domains["d03.com"]
	// event stamps are the exDate passages, not the step boundary (now)
	assert.Equal(t, AddMonths(before, 12), d.ExDate)
	assert.Equal(t, before, d.UpDate)
	assert.NotEqual(t, r.clock.Now(), d.UpDate)

	x := equivScenario(t, ExDateExpire)
	e := x.domains["d03.com"].ExDate
	x.clock.Advance(370 * day)
	x.Settle()
	xd := x.domains["d03.com"]
	require.NotNil(t, xd.RGP)
	assert.Equal(t, e, xd.DeleteAt)
	assert.Equal(t, e, xd.UpDate)
}

// caseEquivScenario opens a verification case with 3d/4d deadlines on a registry with quarantine off.
func caseEquivScenario(t *testing.T, report bool) *Registry {
	t.Helper()
	r := newReg(t, Options{TransferWindow: 5 * day, Seed: 3, Stream: 1, PollEvents: PollAll})
	mustRegistrant(t, r, "regc1")
	for i := 0; i < 3; i++ {
		_, err := r.CreateDomain("reg-a", DomainCreate{Name: fmt.Sprintf("c%02d.com", i), Registrant: "regc1", AuthInfo: "pw"})
		require.NoError(t, err)
	}
	for _, n := range []string{"c00.com", "c01.com"} {
		_, err := r.OpenCase(n, CaseDeadline{After: 3 * day}, CaseDeadline{After: 4 * day})
		require.NoError(t, err)
	}
	if report {
		r.clock.Advance(4 * day) // held, not yet deleted
		r.Settle()
		require.NoError(t, r.ReportCase("c01.com"))
	}
	return r
}

func TestCaseEquivalence(t *testing.T) {
	for _, report := range []bool{false, true} {
		for seed := int64(0); seed < 25; seed++ {
			total := 10 * day
			if report {
				total = 6 * day
			}
			steps := partition(rand.New(rand.NewSource(seed)), total)
			a := caseEquivScenario(t, report)
			a.clock.Advance(total)
			a.Settle()
			b := caseEquivScenario(t, report)
			for _, s := range steps {
				b.clock.Advance(s)
				b.Settle()
			}
			assert.Equal(t, a.Snapshot(), b.Snapshot(), "report=%v seed %d", report, seed)
			require.NoError(t, a.CheckInvariants())
			require.NoError(t, b.CheckInvariants())
			if !report {
				assert.NotContains(t, a.domains, "c00.com")
			} else {
				assert.Contains(t, a.domains, "c01.com")
				assert.NotContains(t, a.domains["c01.com"].Statuses, "serverHold")
			}
		}
	}
}
