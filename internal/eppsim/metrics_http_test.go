//go:build unit

package eppsim

import (
	"bufio"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/promreg"
	"github.com/riftcell/epp-test/pkg/fault"
)

func httpScrape(s *Server) string {
	rec := httptest.NewRecorder()
	promreg.NewHandler(s.Snapshot).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestMetricsSeriesV14OverHTTP(t *testing.T) {
	current := collectV14SeriesWith(t, httpScrape)
	raw, err := os.ReadFile(v14SeriesPath) //nolint:gosec // fixed testdata path
	require.NoError(t, err)
	snapshot := map[string]struct{}{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		snapshot[l] = struct{}{}
	}
	require.NotEmpty(t, snapshot)
	assert.Empty(t, missingSeries(snapshot, current))
}

// seriesValues maps series identity (sorted labels, le normalised as a float) to its value.
func seriesValues(t *testing.T, raw string) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := metricLineRe.FindStringSubmatch(line)
		require.NotNil(t, m, line)
		var kv []string
		for _, p := range labelPairRe.FindAllStringSubmatch(m[2], -1) {
			val := p[2]
			switch {
			case m[1] == "epp_mock_build_info" && p[1] == "version":
				val = "<version>"
			case p[1] == "le":
				f, err := strconv.ParseFloat(val, 64)
				require.NoError(t, err)
				val = strconv.FormatFloat(f, 'g', -1, 64)
			}
			kv = append(kv, p[1]+"="+strconv.Quote(val))
		}
		sort.Strings(kv)
		fields := strings.Fields(line)
		v, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		require.NoError(t, err, line)
		out[m[1]+"{"+strings.Join(kv, ",")+"}"] = v
	}
	return out
}

func TestMetricsParityHTTPvsInProcess(t *testing.T) {
	s, addr := metricsServer(t, strictAuthCfg(), fault.FaultProfile{ResponseDelay: "2ms"})
	c := dialServer(t, addr)
	roundTrip(t, c, helloFrame())
	roundTrip(t, c, domLogin("reg-a", "wrong", "", "M-1"))
	roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "M-2"))
	roundTrip(t, c, domCheck("a.example", "M-3"))
	waitSeries(t, s, "login", "ok")
	waitSeries(t, s, "domain:check", "ok")
	time.Sleep(50 * time.Millisecond)

	text := seriesValues(t, string(s.Metrics()))
	httpv := seriesValues(t, httpScrape(s))
	require.NotEmpty(t, text)
	assert.Equal(t, text, httpv)
}
