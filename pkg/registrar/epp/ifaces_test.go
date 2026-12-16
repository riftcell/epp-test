//go:build unit

package epp_test

import (
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

var (
	_ registrar.SecDNSManager = (*epp.GenericEPPAdapter)(nil)
	_ registrar.RGPRestorer   = (*epp.GenericEPPAdapter)(nil)
)
