package admin

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// LatencyMetricName is the histogram family name.
const LatencyMetricName = "epp_mock_command_duration_seconds"

// LatencyBucket is one cumulative histogram bucket; the last bucket of a series has UpperBound +Inf.
type LatencyBucket struct {
	UpperBound float64
	Count      uint64
}

// RRILatencyMetricName is the RRI mock histogram family name. Its series carry the labels action and result;
// ParseLatencyFamily stores action in LatencySeries.Command and result in LatencySeries.ResultClass.
const RRILatencyMetricName = "rri_mock_command_duration_seconds"

// LatencySeries is the command latency histogram for one command and result class.
type LatencySeries struct {
	Command     string
	ResultClass string          // "ok", "client_error" or "server_error"
	Buckets     []LatencyBucket // cumulative, ascending, ends with +Inf
	Count       uint64
	Sum         float64 // seconds
}

// LatencySnapshot is a parsed or in-process view of epp_mock_command_duration_seconds.
// eppmock Latency and SimServer.Latency both return this type; an empty Series
// slice means no observations yet.
type LatencySnapshot struct{ Series []LatencySeries }

// Find returns the series for a command and result class.
func (s LatencySnapshot) Find(command, resultClass string) (LatencySeries, bool) {
	for _, ser := range s.Series {
		if ser.Command == command && ser.ResultClass == resultClass {
			return ser, true
		}
	}
	return LatencySeries{}, false
}

type latKey struct{ command, class string }

// ParseLatency parses Prometheus text exposition (hand rendered or client_golang)
// and extracts the latency histogram series. Other metrics are ignored.
func ParseLatency(text []byte) (LatencySnapshot, error) {
	return ParseLatencyFamily(text, LatencyMetricName)
}

// ParseLatencyFamily parses the histogram family named family: LatencyMetricName (labels command and
// result_class) or RRILatencyMetricName (labels action and result, stored in Command and ResultClass).
func ParseLatencyFamily(text []byte, family string) (LatencySnapshot, error) {
	cmdLabel, classLabel := "command", "result_class"
	if family == RRILatencyMetricName {
		cmdLabel, classLabel = "action", "result"
	}
	sc := bufio.NewScanner(bytes.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	series := map[latKey]*LatencySeries{}
	hasCount := map[latKey]bool{}
	get := func(k latKey) *LatencySeries {
		s, ok := series[k]
		if !ok {
			s = &LatencySeries{Command: k.command, ResultClass: k.class}
			series[k] = s
		}
		return s
	}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var kind string
		switch {
		case strings.HasPrefix(line, family+"_bucket{"):
			kind = "bucket"
		case strings.HasPrefix(line, family+"_sum{"):
			kind = "sum"
		case strings.HasPrefix(line, family+"_count{"):
			kind = "count"
		default:
			continue
		}
		open := strings.IndexByte(line, '{')
		labels, rest, err := parseLabels(line[open+1:])
		if err != nil {
			return LatencySnapshot{}, fmt.Errorf("admin: latency line %q: %w", line, err)
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return LatencySnapshot{}, fmt.Errorf("admin: latency line %q: missing value", line)
		}
		val, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return LatencySnapshot{}, fmt.Errorf("admin: latency line %q: %w", line, err)
		}
		k := latKey{labels[cmdLabel], labels[classLabel]}
		s := get(k)
		switch kind {
		case "bucket":
			le, ok := labels["le"]
			if !ok {
				return LatencySnapshot{}, fmt.Errorf("admin: latency line %q: missing le label", line)
			}
			ub, err := strconv.ParseFloat(le, 64)
			if err != nil {
				return LatencySnapshot{}, fmt.Errorf("admin: latency line %q: %w", line, err)
			}
			s.Buckets = append(s.Buckets, LatencyBucket{UpperBound: ub, Count: uint64(val)})
		case "sum":
			s.Sum = val
		case "count":
			s.Count = uint64(val)
			hasCount[k] = true
		}
	}
	if err := sc.Err(); err != nil {
		return LatencySnapshot{}, fmt.Errorf("admin: scan latency text: %w", err)
	}
	out := LatencySnapshot{}
	for k, s := range series {
		sort.Slice(s.Buckets, func(i, j int) bool { return s.Buckets[i].UpperBound < s.Buckets[j].UpperBound })
		if !hasCount[k] && len(s.Buckets) > 0 {
			last := s.Buckets[len(s.Buckets)-1]
			if math.IsInf(last.UpperBound, 1) {
				s.Count = last.Count
			}
		}
		out.Series = append(out.Series, *s)
	}
	sort.Slice(out.Series, func(i, j int) bool {
		a, b := out.Series[i], out.Series[j]
		if a.Command != b.Command {
			return a.Command < b.Command
		}
		return a.ResultClass < b.ResultClass
	})
	return out, nil
}

// parseLabels reads `name="value",...}` and returns the labels plus the text after the closing brace.
func parseLabels(s string) (map[string]string, string, error) {
	labels := map[string]string{}
	i := 0
	for {
		for i < len(s) && (s[i] == ' ' || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			return nil, "", fmt.Errorf("unterminated label set")
		}
		if s[i] == '}' {
			return labels, s[i+1:], nil
		}
		eq := strings.IndexByte(s[i:], '=')
		if eq < 0 {
			return nil, "", fmt.Errorf("label without '='")
		}
		name := strings.TrimSpace(s[i : i+eq])
		i += eq + 1
		if i >= len(s) || s[i] != '"' {
			return nil, "", fmt.Errorf("label %q value not quoted", name)
		}
		i++
		var b strings.Builder
		closed := false
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				switch s[i+1] {
				case 'n':
					b.WriteByte('\n')
				default:
					b.WriteByte(s[i+1])
				}
				i += 2
				continue
			}
			if c == '"' {
				closed = true
				i++
				break
			}
			b.WriteByte(c)
			i++
		}
		if !closed {
			return nil, "", fmt.Errorf("label %q value unterminated", name)
		}
		labels[name] = b.String()
	}
}
