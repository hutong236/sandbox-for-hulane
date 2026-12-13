package domain

import "testing"

func TestTransitions(t *testing.T) {
	for _, p := range [][2]State{{Pending, Creating}, {Creating, Ready}, {Ready, Busy}, {Busy, Ready}, {Busy, Quarantined}, {Quarantined, Deleting}, {Deleting, Deleted}} {
		if !CanTransition(p[0], p[1]) {
			t.Fatalf("expected %v", p)
		}
	}
	for _, p := range [][2]State{{Deleted, Ready}, {Quarantined, Busy}, {Ready, Deleted}, {Busy, Deleted}, {"unknown", Ready}} {
		if CanTransition(p[0], p[1]) {
			t.Fatalf("forbidden %v", p)
		}
	}
}
func TestMandatoryReady(t *testing.T) {
	if (Capabilities{}).MandatoryReady() {
		t.Fatal("unverified capabilities cannot be ready")
	}
}
