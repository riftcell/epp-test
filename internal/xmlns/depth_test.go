//go:build unit

package xml

import (
	"strings"
	"testing"
)

type depthNode struct {
	A *depthNode `xml:"a"`
}

func nested(n int) string {
	return strings.Repeat("<a>", n) + strings.Repeat("</a>", n)
}

func TestUnmarshalDepthCapRejectsDeepDocument(t *testing.T) {
	var v depthNode
	err := Unmarshal([]byte(nested(20000)), &v)
	if err == nil || !strings.Contains(err.Error(), "exceeded max depth") {
		t.Fatalf("want exceeded max depth error, got %v", err)
	}
}

func TestUnmarshalDepthCapAllowsShallowDocument(t *testing.T) {
	var v depthNode
	if err := Unmarshal([]byte(nested(100)), &v); err != nil {
		t.Fatalf("100-level document must decode: %v", err)
	}
}

func TestDecoderStackDepthBalanced(t *testing.T) {
	d := NewDecoder(strings.NewReader(nested(50)))
	for {
		if _, err := d.Token(); err != nil {
			break
		}
	}
	if d.stkDepth != 0 {
		t.Fatalf("stkDepth = %d after full parse, want 0", d.stkDepth)
	}
}
