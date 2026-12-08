package repository

import (
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

func TestUserEntityToServicePreservesMembershipFields(t *testing.T) {
	tierID := int64(42)
	got := userEntityToService(&dbent.User{
		MembershipTierID:     &tierID,
		MembershipTierName:   "Sidecar Bronze",
		MembershipTierManual: true,
		MembershipExempt:     true,
	})

	if got.MembershipTierID == nil || *got.MembershipTierID != tierID {
		t.Fatalf("membership tier ID not preserved: %#v", got.MembershipTierID)
	}
	if got.MembershipTierName != "Sidecar Bronze" {
		t.Fatalf("membership tier name not preserved: %q", got.MembershipTierName)
	}
	if !got.MembershipTierManual {
		t.Fatal("membership manual flag not preserved")
	}
	if !got.MembershipExempt {
		t.Fatal("membership exempt flag not preserved")
	}
}
