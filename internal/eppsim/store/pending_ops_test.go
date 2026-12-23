package store

import "testing"

func TestParsePendingActions(t *testing.T) {
	got, err := ParsePendingActions("create, Renew")
	if err != nil || got != PendingCreate|PendingRenew {
		t.Fatalf("got %v %v", got, err)
	}
	if got, _ = ParsePendingActions("all"); got != PendingAll {
		t.Fatalf("all = %v", got)
	}
	if got, err = ParsePendingActions(""); got != 0 || err != nil {
		t.Fatalf("empty = %v %v", got, err)
	}
	if _, err = ParsePendingActions("bogus"); err == nil {
		t.Fatal("want error")
	}
	if !got.Has(0) == false || PendingAll.Has(PendingTransfer) == false {
		t.Fatal("Has")
	}
}
