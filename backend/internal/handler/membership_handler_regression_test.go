//go:build unit

package handler

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMembershipMyInfoThresholdTieUsesSortOrderAndID(t *testing.T) {
	tiers := []MembershipTier{
		{ID: 9, Name: "low sort", ThresholdCNY: 100, SortOrder: 1, Enabled: true},
		{ID: 3, Name: "lower id", ThresholdCNY: 100, SortOrder: 2, Enabled: true},
		{ID: 4, Name: "winner", ThresholdCNY: 100, SortOrder: 2, Enabled: true},
	}
	for i := 0; i < 3; i++ {
		got := buildMembershipMyInfo(100, nil, "", false, false, tiers)
		require.Equal(t, int64PtrForMembershipTest(4), got.MembershipTierID)
		require.Equal(t, "winner", got.MembershipTierName)
		tiers = append(tiers[1:], tiers[0])
	}
}

func TestMembershipMyInfoUsesResolvedIdentity(t *testing.T) {
	tiers := membershipMyInfoTestTiers()
	for _, tc := range []struct {
		name     string
		total    float64
		manual   bool
		id       *int64
		stored   string
		want     *int64
		wantName string
	}{
		{"auto stale name", 300, false, int64PtrForMembershipTest(2), "Gold", int64PtrForMembershipTest(1), "Silver"},
		{"auto stale below threshold", 10, false, int64PtrForMembershipTest(2), "Gold", nil, ""},
		{"manual id wins conflicting name", 10, true, int64PtrForMembershipTest(2), "Silver", int64PtrForMembershipTest(2), "Gold"},
		{"manual missing id does not fall back to name", 10, true, int64PtrForMembershipTest(99), "Silver", int64PtrForMembershipTest(99), "Silver"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := buildMembershipMyInfo(tc.total, tc.id, tc.stored, tc.manual, false, tiers)
			require.Equal(t, tc.want, got.MembershipTierID)
			require.Equal(t, tc.wantName, got.MembershipTierName)
			if got.CurrentTier != nil {
				require.Equal(t, got.CurrentTier.ID, *got.MembershipTierID)
				require.Equal(t, got.CurrentTier.Name, got.MembershipTierName)
			}
			if tc.manual && tc.id != nil && *tc.id == 99 {
				require.Nil(t, got.CurrentTier)
			}
		})
	}
	tiers[1].ThresholdCNY = 200
	got := buildMembershipMyInfo(300, int64PtrForMembershipTest(1), "Silver", false, false, tiers)
	require.Equal(t, int64PtrForMembershipTest(2), got.MembershipTierID)
	require.Equal(t, "Gold", got.MembershipTierName)
}
