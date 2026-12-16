//go:build unit

package nicat

import "github.com/riftcell/epp-test/pkg/registrar"

var (
	_ registrar.SecDNSManager = (*NiCATAdapter)(nil)
	_ registrar.RGPRestorer   = (*NiCATAdapter)(nil)
)
