//go:build unit

package internetx

import "github.com/riftcell/epp-test/pkg/registrar"

var (
	_ registrar.SecDNSManager = (*InternetXAdapter)(nil)
	_ registrar.RGPRestorer   = (*InternetXAdapter)(nil)
)
