//go:build unit

package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserFromServiceAdmin_MapsMembershipFields(t *testing.T) {
	t.Parallel()

	tierID := int64(7)
	out := UserFromServiceAdmin(&service.User{
		ID:                   42,
		Email:                "member@example.com",
		TotalRecharged:       320,
		MembershipTierID:     &tierID,
		MembershipTierName:   "Gold",
		MembershipTierManual: true,
		MembershipExempt:     true,
	})

	require.NotNil(t, out)
	require.True(t, out.MembershipExempt)
	require.NotNil(t, out.MembershipTierID)
	require.Equal(t, int64(7), *out.MembershipTierID)
	require.Equal(t, "Gold", out.MembershipTierName)
	require.True(t, out.MembershipTierManual)

	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))
	require.Equal(t, true, payload["membership_exempt"])
	require.Equal(t, float64(7), payload["membership_tier_id"])
	require.Equal(t, "Gold", payload["membership_tier_name"])
	require.Equal(t, true, payload["membership_tier_manual"])
	require.Equal(t, float64(320), payload["total_recharged"])
}

func TestUserFromServiceAdmin_MembershipDefaultsSerializeExplicitly(t *testing.T) {
	t.Parallel()

	out := UserFromServiceAdmin(&service.User{ID: 43, Email: "plain@example.com"})
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	require.Contains(t, payload, "membership_exempt")
	require.Equal(t, false, payload["membership_exempt"])
	require.Contains(t, payload, "membership_tier_id")
	require.Nil(t, payload["membership_tier_id"])
	require.Contains(t, payload, "membership_tier_name")
	require.Equal(t, "", payload["membership_tier_name"])
	require.Contains(t, payload, "membership_tier_manual")
	require.Equal(t, false, payload["membership_tier_manual"])
}

func TestUserFromService_DoesNotExposeMembershipAdminFields(t *testing.T) {
	t.Parallel()

	tierID := int64(7)
	out := UserFromService(&service.User{
		ID:               44,
		Email:            "user@example.com",
		MembershipTierID: &tierID,
		MembershipExempt: true,
	})
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))

	require.NotContains(t, payload, "membership_exempt")
	require.NotContains(t, payload, "membership_tier_id")
	require.NotContains(t, payload, "membership_tier_name")
	require.NotContains(t, payload, "membership_tier_manual")
}
