package handler

import "testing"

func TestIsAutoMembershipTierUsesEnabledFlagForCustomKeys(t *testing.T) {
	tests := []struct {
		name string
		tier MembershipTier
		want bool
	}{
		{name: "enabled custom key", tier: MembershipTier{TierKey: "partner-vip", Enabled: true}, want: true},
		{name: "enabled built in key", tier: MembershipTier{TierKey: "silver", Enabled: true}, want: true},
		{name: "disabled tier", tier: MembershipTier{TierKey: "gold", Enabled: false}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isAutoMembershipTier(tt.tier); got != tt.want {
				t.Fatalf("isAutoMembershipTier(%+v) = %v, want %v", tt.tier, got, tt.want)
			}
		})
	}
}
