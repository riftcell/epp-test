package eppmock

import (
	"errors"
	"testing"
	"time"
)

func TestPollEventClassesVersionGate(t *testing.T) {
	for name, opt := range map[string]Option{
		"WithPollEventClasses":       WithPollEvents(PollSuspend),
		"WithPollEventPanData":       WithPollEventPanData(),
		"WithContactCleanupInterval": WithContactCleanupInterval(time.Hour),
		"WithPendingActions":         WithPendingActions(PendingCreate),
		"WithQuarantine":             WithQuarantine(time.Hour),
	} {
		o := build(opt)
		if err := checkImageVersion("img", "1.4.0", o.requires); !errors.Is(err, ErrImageTooOld) {
			t.Errorf("%s: want ErrImageTooOld on 1.4.0, got %v", name, err)
		}
		if err := checkImageVersion("img", "1.5.0", o.requires); err != nil {
			t.Errorf("%s: 1.5.0 refused: %v", name, err)
		}
	}
	o := build(WithPollEvents(PollPurge))
	if err := checkImageVersion("img", "1.4.0", o.requires); err != nil {
		t.Errorf("old classes must stay at 1.4.0: %v", err)
	}
}
