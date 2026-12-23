package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Phase 21 lifecycle-realism settings. Every default is zero/off/empty so a bare start keeps v1.3 behaviour.
const (
	envGrace                  = "EPP_MOCK_GRACE"
	envAddGrace               = "EPP_MOCK_ADD_GRACE"
	envRenewGrace             = "EPP_MOCK_RENEW_GRACE"
	envAutoRenewGrace         = "EPP_MOCK_AUTORENEW_GRACE"
	envTransferGrace          = "EPP_MOCK_TRANSFER_GRACE"
	envExdateMode             = "EPP_MOCK_EXDATE_MODE"
	envTransferLock           = "EPP_MOCK_TRANSFER_LOCK"
	envContactTransfer        = "EPP_MOCK_CONTACT_TRANSFER"
	envHostAttr               = "EPP_MOCK_HOST_ATTR"
	envRestoreMode            = "EPP_MOCK_RESTORE_MODE"
	envPollFormat             = "EPP_MOCK_POLL_FORMAT"
	envPollEvents             = "EPP_MOCK_POLL_EVENTS"
	envPollEventPanData       = "EPP_MOCK_POLL_EVENT_PANDATA"
	envPendingActions         = "EPP_MOCK_PENDING_ACTIONS"
	envContactCleanupInterval = "EPP_MOCK_CONTACT_CLEANUP_INTERVAL"
	envQuarantine             = "EPP_MOCK_QUARANTINE"

	envLifecycleDefaults = "EPP_MOCK_LIFECYCLE_DEFAULTS"
)

// lifecycleEnv holds the environment-derived defaults of the lifecycle flags.
type lifecycleEnv struct {
	grace, contactTransfer, hostAttr, lifecycleDefaults, pollEventPanData bool
	addGrace, renewGrace, autoRenewGrace, transferGrace                   time.Duration
	transferLock                                                          time.Duration
	contactCleanupInterval, quarantine                                    time.Duration
	exdateMode, pollEvents, pendingActions, restoreMode, pollFormat       string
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
	if e.hostAttr, err = envBool(envHostAttr, false); err != nil {
		return e, err
	}
	if e.lifecycleDefaults, err = envBool(envLifecycleDefaults, false); err != nil {
		return e, err
	}
	if e.pollEventPanData, err = envBool(envPollEventPanData, false); err != nil {
		return e, err
	}
	for _, it := range []struct {
		dst *time.Duration
		key string
	}{
		{&e.addGrace, envAddGrace}, {&e.renewGrace, envRenewGrace}, {&e.autoRenewGrace, envAutoRenewGrace},
		{&e.transferGrace, envTransferGrace}, {&e.transferLock, envTransferLock}, {&e.contactCleanupInterval, envContactCleanupInterval},
		{&e.quarantine, envQuarantine},
	} {
		if *it.dst, err = envDurationNone(it.key, 0); err != nil {
			return e, err
		}
	}
	e.exdateMode = envString(envExdateMode, "")
	e.pollEvents = envString(envPollEvents, "")
	e.pendingActions = envString(envPendingActions, "")
	e.restoreMode = envString(envRestoreMode, "")
	e.pollFormat = envString(envPollFormat, "")
	return e, nil
}

// lifecycleFlags holds the pointers to the lifecycle flag values.
type lifecycleFlags struct {
	grace, contactTransfer, hostAttr, lifecycleDefaults, pollEventPanData *bool
	addGrace, renewGrace, autoRenewGrace, transferGrace                   *time.Duration
	transferLock                                                          *time.Duration
	contactCleanupInterval, quarantine                                    *time.Duration
	exdateMode, pollEvents, pendingActions, restoreMode, pollFormat       *string
}

// registerLifecycleFlags registers the Phase 21 flags on fs.
func registerLifecycleFlags(fs *flag.FlagSet, e lifecycleEnv) lifecycleFlags {
	return lifecycleFlags{
		grace:                  fs.Bool("grace", e.grace, "RFC 3915 grace statuses (addPeriod, renewPeriod, autoRenewPeriod, transferPeriod); needs --rgp; not --delete-grace; default from $EPP_MOCK_GRACE, else false"),
		addGrace:               fs.Duration("add-grace", e.addGrace, "addPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_ADD_GRACE, else 0"),
		renewGrace:             fs.Duration("renew-grace", e.renewGrace, "renewPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_RENEW_GRACE, else 0"),
		autoRenewGrace:         fs.Duration("autorenew-grace", e.autoRenewGrace, "autoRenewPeriod length with --grace; 0 = 45d; default from $EPP_MOCK_AUTORENEW_GRACE, else 0"),
		transferGrace:          fs.Duration("transfer-grace", e.transferGrace, "transferPeriod length with --grace; 0 = 5d; default from $EPP_MOCK_TRANSFER_GRACE, else 0"),
		exdateMode:             fs.String("exdate-mode", e.exdateMode, "expiry behaviour at exDate: off|autorenew|expire; default from $EPP_MOCK_EXDATE_MODE, else off"),
		transferLock:           fs.Duration("transfer-lock", e.transferLock, "reject transfer requests this long after create/transfer; 0 = off; default from $EPP_MOCK_TRANSFER_LOCK, else 0"),
		contactTransfer:        fs.Bool("contact-transfer", e.contactTransfer, "enable contact transfer commands; default from $EPP_MOCK_CONTACT_TRANSFER, else false"),
		hostAttr:               fs.Bool("host-attr", e.hostAttr, "accept inline nameservers (domain:hostAttr, RFC 5731) on domain create and update; --lifecycle-defaults turns it on for nicat and internetx; without it hostAttr answers 2102; default from $EPP_MOCK_HOST_ATTR, else false"),
		pollFormat:             fs.String("poll-format", e.pollFormat, "poll message format: generic (default) or profile (registry-specific payloads); default from $EPP_MOCK_POLL_FORMAT, else generic"),
		restoreMode:            fs.String("restore-mode", e.restoreMode, "rgp:restore flow: report (request then report, two-step) or request (op=request restores at once, no report step); default from $EPP_MOCK_RESTORE_MODE, else report"),
		lifecycleDefaults:      fs.Bool("lifecycle-defaults", e.lifecycleDefaults, "apply the built-in lifecycle default set of --profile (nicat, internetx, eurid): grace windows, transfer settings, expiry mode, authInfo validity; explicit flags and env vars win; needs a built-in profile and --mode=stateful; default from $EPP_MOCK_LIFECYCLE_DEFAULTS, else false"),
		pollEventPanData:       fs.Bool("poll-event-pandata", e.pollEventPanData, "attach domain:panData to the registry_lock, registry_unlock, suspend and reinstate poll messages (never contact_cleanup); default from $EPP_MOCK_POLL_EVENT_PANDATA, else false"),
		contactCleanupInterval: fs.Duration("contact-cleanup-interval", e.contactCleanupInterval, "delete unreferenced contacts each time the virtual clock crosses a multiple of this interval from the clock start (poll class contact_cleanup notifies sponsors); none or 0 = off; default from $EPP_MOCK_CONTACT_CLEANUP_INTERVAL, else off"),
		quarantine:             fs.Duration("quarantine", e.quarantine, "EURid-style quarantine after a delete or expiry: the domain is frozen, restorable by renew and purged after this long (poll class quarantine_purge notifies the sponsor); none or 0 = off; cannot be combined with --rgp or --delete-grace; default from $EPP_MOCK_QUARANTINE, else off"),
		pendingActions:         fs.String("pending-actions", e.pendingActions, "comma list of commands that become pending actions awaiting registry approval: create,renew,transfer,update or all; default from $EPP_MOCK_PENDING_ACTIONS, else none"),
		pollEvents:             fs.String("poll-events", e.pollEvents, "comma list of server-initiated poll message classes: purge,expiry,autorenew,restore,status,registry_lock,registry_unlock,suspend,reinstate,contact_cleanup or all; default from $EPP_MOCK_POLL_EVENTS, else none"),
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
		{"transfer-grace", *l.transferGrace}, {"transfer-lock", *l.transferLock}, {"contact-cleanup-interval", *l.contactCleanupInterval},
		{"quarantine", *l.quarantine},
	} {
		if p.d < 0 && p.d != store.DurationNone {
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
	cfg.HostAttr, cfg.RestoreMode = *l.hostAttr, *l.restoreMode
	cfg.PollFormat = *l.pollFormat
	cfg.LifecycleDefaults = *l.lifecycleDefaults
	cfg.PollEventPanData = *l.pollEventPanData
	cfg.PendingActions = *l.pendingActions
	cfg.ContactCleanupInterval = *l.contactCleanupInterval
	cfg.Quarantine = *l.quarantine
}

// lifecycleFlagNames lists the flag names for the stateless-ignored warning.
var lifecycleFlagNames = map[string]bool{
	"grace": true, "add-grace": true, "renew-grace": true, "autorenew-grace": true, "transfer-grace": true,
	"exdate-mode": true, "transfer-lock": true, "contact-transfer": true, "host-attr": true, "restore-mode": true, "poll-format": true, "poll-events": true, "poll-event-pandata": true, "pending-actions": true, "contact-cleanup-interval": true, "quarantine": true, "lifecycle-defaults": true,
}

// explicitSources labels each lifecycle setting set by flag or env with "flag" or "env" for the startup log.
func explicitSources(given map[string]bool) map[string]string {
	out := map[string]string{}
	for _, it := range []struct{ name, env string }{
		{"grace", envGrace}, {"add-grace", envAddGrace}, {"renew-grace", envRenewGrace},
		{"autorenew-grace", envAutoRenewGrace}, {"transfer-grace", envTransferGrace},
		{"exdate-mode", envExdateMode}, {"transfer-lock", envTransferLock},
		{"contact-transfer", envContactTransfer}, {"host-attr", envHostAttr}, {"restore-mode", envRestoreMode}, {"poll-format", envPollFormat}, {"poll-event-pandata", envPollEventPanData}, {"contact-cleanup-interval", envContactCleanupInterval}, {"quarantine", envQuarantine}, {"rgp", envRGP}, {"delete-grace", envDeleteGrace},
		{"transfer-window", envTransferWindow}, {"rgp-redemption", envRGPRedemption},
		{"rgp-pending-delete", envRGPPendingDelete}, {"rgp-pending-restore", envRGPPendingRestore},
	} {
		switch {
		case given[it.name]:
			out[it.name] = "flag"
		case strings.TrimSpace(os.Getenv(it.env)) != "":
			out[it.name] = "env"
		}
	}
	return out
}
