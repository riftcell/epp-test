//go:build unit

package eurid

import "github.com/riftcell/epp-test/pkg/registrar"

var (
	_ registrar.SecDNSManager = (*EURidAdapter)(nil)
	_ registrar.RGPRestorer   = (*EURidAdapter)(nil)
)
