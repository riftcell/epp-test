package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
)

// Phase 21 lifecycle-realism settings. Every default is zero/off/empty so a bare start keeps v1.3 behaviour.
const (
	envGrace           = "EPP_MOCK_GRACE"
	envAddGrace        = "EPP_MOCK_ADD_GRACE"
	envRenewGrace      = "EPP_MOCK_RENEW_GRACE"
	envAutoRenewGrace  = "EPP_MOCK_AUTORENEW_GRACE"
	envTransferGrace   = "EPP_MOCK_TRANSFER_GRACE"
	envExdateMode      = "EPP_MOCK_EXDATE_MODE"
	envTransferLock    = "EPP_MOCK_TRANSFER_LOCK"
	envContactTransfer = "EPP_MOCK_CONTACT_TRANSFER"
	envPollEvents      = "EPP_MOCK_POLL_EVENTS"
)

// lifecycleEnv holds the environment-derived defaults of the lifecycle flags.
type lifecycleEnv struct {
	grace, contactTransfer                              bool
	addGrace, renewGrace, autoRenewGrace, transferGrace time.Duration
	transferLock                                        time.Duration
	exdateMode, pollEvents                              string
}

// loadLifecycleEnv reads and validates the lifecycle environment variables.
func loadLifecycleEnv() (lifecycleEnv, error) {
	var (
		e   lifecycleEnv
		err error
	)
	if e.grace, err = envBool(envGrace, false); err != nil {
		return e, err
	}
	if e.contactTransfer, err = envBool(envContactTransfer, false); err != nil {
		return e, err
	}
	for _, it := range []struct {
		dst *time.Duration
		key string
	}{
		{&e.addGrace, envAddGrace}, {&e.renewGrace, envRenewGrace}, {&e.autoRenewGrace, envAutoRenewGrace},
		{&e.transferGrace, envTransferGrace}, {&e.transferLock, envTransferLock},
	} {
		if *it.dst, err = envDuration(it.key, 0); err != nil {
			return e, err
		}
	}
	e.exdateMode = envString(envExdateMode, "")
	e.pollEvents = envString(envPollEvents, "")
	return e, nil
}

// lifecycleFlags holds the pointers to the lifecycle flag values.
type lifecycleFlags struct {
	grace, contactTransfer                              *bool
	addGrace, renewGrace, autoRenewGrace, transferGrace *time.Duration
	transferLock                                        *time.Duration
	exdateMode, pollEvents                              *string
}

// registerLifecycleFlags registers the Phase 21 flags on fs.
func registerLifecycleFlags(fs *flag.FlagSet, e lifecycleEnv) lifecycleFlags {
	return lifecycleFlags{
		grace:           fs.Bool("grace", e.grace, "RFC 3915 grace statuses (addPeriod, renewPeriod, autoRenewPeriod, transferPeriod); needs --rgp; not --delete-grace; default from $EPP_MOCK_GRACE, else false"),
		addGrace:        fs.Duration("add-grace", e.addGrace, "addPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_ADD_GRACE, else 0"),
		renewGrace:      fs.Duration("renew-grace", e.renewGrace, "renewPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_RENEW_GRACE, else 0"),
		autoRenewGrace:  fs.Duration("autorenew-grace", e.autoRenewGrace, "autoRenewPeriod length with --grace; 0 = 45d; default from $EPP_MOCK_AUTORENEW_GRACE, else 0"),
		transferGrace:   fs.Duration("transfer-grace", e.transferGrace, "transferPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_TRANSFER_GRACE, else 0"),
		exdateMode:      fs.String("exdate-mode", e.exdateMode, "expiry behaviour at exDate: off|autorenew|expire; default from $EPP_MOCK_EXDATE_MODE, else off"),
		transferLock:    fs.Duration("transfer-lock", e.transferLock, "reject transfer requests this long after create/transfer; 0 = off; default from $EPP_MOCK_TRANSFER_LOCK, else 0"),
		contactTransfer: fs.Bool("contact-transfer", e.contactTransfer, "enable contact transfer commands; default from $EPP_MOCK_CONTACT_TRANSFER, else false"),
		pollEvents:      fs.String("poll-events", e.pollEvents, "comma list of server-initiated poll message classes: purge,expiry,autorenew,restore,status or all; default from $EPP_MOCK_POLL_EVENTS, else none"),
	}
}

// validate rejects negative durations and --grace without --rgp. Invalid exdate-mode and poll-events values are
// rejected by eppsim.NewServer with their own error text.
func (l lifecycleFlags) validate(rgp bool) error {
	for _, p := range []struct {
		name string
		d    time.Duration
	}{
		{"add-grace", *l.addGrace}, {"renew-grace", *l.renewGrace}, {"autorenew-grace", *l.autoRenewGrace},
		{"transfer-grace", *l.transferGrace}, {"transfer-lock", *l.transferLock},
	} {
		if p.d < 0 {
			return fmt.Errorf("--%s must not be negative", p.name)
		}
	}
	if *l.grace && !rgp {
		return errors.New(eppsim.ErrGraceNeedsRGP.Error())
	}
	return nil
}

// apply copies the lifecycle settings into cfg.
func (l lifecycleFlags) apply(cfg *eppsim.Config) {
	cfg.Grace, cfg.AddGrace, cfg.RenewGrace = *l.grace, *l.addGrace, *l.renewGrace
	cfg.AutoRenewGrace, cfg.TransferGrace = *l.autoRenewGrace, *l.transferGrace
	cfg.ExDateMode, cfg.TransferLock = *l.exdateMode, *l.transferLock
	cfg.ContactTransfer, cfg.PollEvents = *l.contactTransfer, *l.pollEvents
}

// lifecycleFlagNames lists the flag names for the stateless-ignored warning.
var lifecycleFlagNames = map[string]bool{
	"grace": true, "add-grace": true, "renew-grace": true, "autorenew-grace": true, "transfer-grace": true,
	"exdate-mode": true, "transfer-lock": true, "contact-transfer": true, "poll-events": true,
}
