//go:build unit

package handler

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func membershipMyInfoTestTiers() []MembershipTier {
	return []MembershipTier{
		{ID: 1, Name: "Silver", TierKey: "silver", ThresholdCNY: 100, RechargeMultiplier: 1.02, Enabled: true},
		{ID: 2, Name: "Gold", TierKey: "gold", ThresholdCNY: 500, RechargeMultiplier: 1.05, Enabled: true},
		{ID: 3, Name: "Partner", TierKey: "partner", ThresholdCNY: 300, RechargeMultiplier: 1.1, Enabled: false},
	}
}

func int64PtrForMembershipTest(v int64) *int64 { return &v }

func TestBuildMembershipMyInfo(t *testing.T) {
	tiers := membershipMyInfoTestTiers()

	tests := []struct {
		name           string
		total          float64
		tierID         *int64
		tierName       string
		manual         bool
		exempt         bool
		tiers          []MembershipTier
		wantEnabled    bool
		wantTierID     *int64
		wantTierName   string
		wantCurrentID  int64 // 0 = nil
		wantNextID     int64 // 0 = nil
		wantProgress   float64
		wantAmountNext float64
	}{
		{
			name:  "exempt disables membership info even with stored tier",
			total: 300, tierID: int64PtrForMembershipTest(1), tierName: "Silver",
			exempt: true, tiers: tiers,
			wantEnabled: false, wantTierID: nil, wantTierName: "",
			wantProgress: 0, wantAmountNext: 0,
		},
		{
			name:  "exempt with manual tier still disabled",
			total: 800, tierID: int64PtrForMembershipTest(2), tierName: "Gold",
			manual: true, exempt: true, tiers: tiers,
			wantEnabled: false, wantTierID: nil, wantTierName: "",
			wantProgress: 0, wantAmountNext: 0,
		},
		{
			name:  "auto tier mid progress",
			total: 300, tiers: tiers,
			wantEnabled: true, wantTierID: int64PtrForMembershipTest(1), wantTierName: "Silver",
			wantCurrentID: 1, wantNextID: 2, wantProgress: 50, wantAmountNext: 200,
		},
		{
			name:  "auto below first tier",
			total: 50, tiers: tiers,
			wantEnabled: true, wantTierID: nil, wantTierName: "",
			wantCurrentID: 0, wantNextID: 1, wantProgress: 50, wantAmountNext: 50,
		},
		{
			name:  "auto top tier",
			total: 800, tiers: tiers,
			wantEnabled: true, wantTierID: int64PtrForMembershipTest(2), wantTierName: "Gold",
			wantCurrentID: 2, wantNextID: 0, wantProgress: 100, wantAmountNext: 0,
		},
		{
			name:  "manual tier by id ignores recharge total",
			total: 10, tierID: int64PtrForMembershipTest(1), tierName: "Silver",
			manual: true, tiers: tiers,
			wantEnabled: true, wantTierID: int64PtrForMembershipTest(1), wantTierName: "Silver",
			wantCurrentID: 1, wantNextID: 2, wantProgress: 0, wantAmountNext: 490,
		},
		{
			name:  "manual non-auto tier by name picks next higher auto tier",
			total: 400, tierName: "partner",
			manual: true, tiers: tiers,
			wantEnabled: true, wantTierID: int64PtrForMembershipTest(3), wantTierName: "Partner",
			wantCurrentID: 3, wantNextID: 2, wantProgress: 50, wantAmountNext: 100,
		},
		{
			name:  "manual tier not found",
			total: 1000, tierID: int64PtrForMembershipTest(99),
			manual: true, tiers: tiers,
			wantEnabled: true, wantTierID: int64PtrForMembershipTest(99), wantTierName: "",
			wantCurrentID: 0, wantNextID: 0, wantProgress: 100, wantAmountNext: 0,
		},
		{
			name:  "no tiers configured",
			total: 123, tiers: nil,
			wantEnabled: true, wantTierID: nil, wantTierName: "",
			wantCurrentID: 0, wantNextID: 0, wantProgress: 100, wantAmountNext: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildMembershipMyInfo(tt.total, tt.tierID, tt.tierName, tt.manual, tt.exempt, tt.tiers)

			require.Equal(t, tt.total, got.TotalRecharged)
			require.Equal(t, tt.wantEnabled, got.MembershipEnabled)
			require.Equal(t, tt.exempt, got.MembershipExempt)
			require.Equal(t, !got.MembershipExempt, got.MembershipEnabled)
			require.Equal(t, tt.manual, got.MembershipTierManual)
			require.Equal(t, tt.wantTierID, got.MembershipTierID)
			require.Equal(t, tt.wantTierName, got.MembershipTierName)
			if tt.wantCurrentID == 0 {
				require.Nil(t, got.CurrentTier)
			} else {
				require.NotNil(t, got.CurrentTier)
				require.Equal(t, tt.wantCurrentID, got.CurrentTier.ID)
			}
			if tt.wantNextID == 0 {
				require.Nil(t, got.NextTier)
			} else {
				require.NotNil(t, got.NextTier)
				require.Equal(t, tt.wantNextID, got.NextTier.ID)
			}
			require.InDelta(t, tt.wantProgress, got.ProgressPercent, 1e-9)
			require.InDelta(t, tt.wantAmountNext, got.AmountToNextTier, 1e-9)
		})
	}
}

func TestBuildMembershipMyInfoExemptJSONContract(t *testing.T) {
	got := buildMembershipMyInfo(250, int64PtrForMembershipTest(1), "Silver", false, true, membershipMyInfoTestTiers())

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	require.Equal(t, false, payload["membership_enabled"])
	require.Equal(t, true, payload["membership_exempt"])
	require.Contains(t, payload, "current_tier")
	require.Nil(t, payload["current_tier"])
	require.Contains(t, payload, "next_tier")
	require.Nil(t, payload["next_tier"])
	require.Contains(t, payload, "membership_tier_id")
	require.Nil(t, payload["membership_tier_id"])
	require.Equal(t, "", payload["membership_tier_name"])
	require.Equal(t, float64(0), payload["progress_percent"])
	require.Equal(t, float64(0), payload["amount_to_next_tier"])
	require.Equal(t, float64(250), payload["total_recharged"])
}

func TestBuildMembershipMyInfoEnabledJSONContract(t *testing.T) {
	got := buildMembershipMyInfo(300, nil, "", false, false, membershipMyInfoTestTiers())

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	require.Equal(t, true, payload["membership_enabled"])
	require.Equal(t, false, payload["membership_exempt"])
	require.Equal(t, float64(1), payload["membership_tier_id"])
}
