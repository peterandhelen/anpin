//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// membershipUserRepoStub 复用 userRepoStub，额外记录 Update 时提交的字段集合。
type membershipUserRepoStub struct {
	*userRepoStub
	lastUpdated *User
	lastFields  UserUpdateFields
}

func (s *membershipUserRepoStub) Update(_ context.Context, user *User, fields UserUpdateFields) error {
	clone := *user
	s.lastUpdated = &clone
	s.lastFields = fields
	return nil
}

func newMembershipUpdateTestService(t *testing.T, user *User, withEntClient bool) (*adminServiceImpl, *membershipUserRepoStub) {
	t.Helper()
	repo := &membershipUserRepoStub{userRepoStub: &userRepoStub{user: user}}
	svc := &adminServiceImpl{
		userRepo:       repo,
		redeemCodeRepo: &redeemRepoStub{},
	}
	if withEntClient {
		// 种子等级：Silver(id=1, 50)、Gold(id=2, 200)、Disabled(id=3, 100, enabled=false)。
		svc.entClient = newPaymentConfigServiceTestClient(t)
	}
	return svc, repo
}

func TestAdminService_UpdateUser_MembershipReEnableRecalculatesAutoTier(t *testing.T) {
	staleTier := int64(2)
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 120, MembershipTierID: &staleTier, MembershipTierName: "Gold", MembershipExempt: true}
	svc, repo := newMembershipUpdateTestService(t, user, true)

	enabled := false
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipExempt: &enabled})
	require.NoError(t, err)
	require.False(t, updated.MembershipExempt)
	require.NotNil(t, updated.MembershipTierID)
	require.Equal(t, int64(1), *updated.MembershipTierID)
	require.Equal(t, "Silver", updated.MembershipTierName)

	require.NotNil(t, repo.lastUpdated)
	require.True(t, repo.lastFields.MembershipExempt)
	require.True(t, repo.lastFields.MembershipTierID)
	require.True(t, repo.lastFields.MembershipTierName)
}

func TestAdminService_UpdateUser_MembershipReEnableClearsTierWhenNoneReached(t *testing.T) {
	staleTier := int64(2)
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 10, MembershipTierID: &staleTier, MembershipTierName: "Gold", MembershipExempt: true}
	svc, repo := newMembershipUpdateTestService(t, user, true)

	enabled := false
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipExempt: &enabled})
	require.NoError(t, err)
	require.Nil(t, updated.MembershipTierID)
	require.Equal(t, "", updated.MembershipTierName)
	require.True(t, repo.lastFields.MembershipTierID)
	require.True(t, repo.lastFields.MembershipTierName)
}

func TestAdminService_UpdateUser_MembershipReEnableSkipsWithoutEntClient(t *testing.T) {
	staleTier := int64(2)
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 120, MembershipTierID: &staleTier, MembershipTierName: "Gold", MembershipExempt: true}
	svc, repo := newMembershipUpdateTestService(t, user, false)

	enabled := false
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipExempt: &enabled})
	require.NoError(t, err)
	require.False(t, updated.MembershipExempt)
	require.NotNil(t, updated.MembershipTierID)
	require.Equal(t, int64(2), *updated.MembershipTierID)
	require.Equal(t, "Gold", updated.MembershipTierName)
	require.True(t, repo.lastFields.MembershipExempt)
	require.False(t, repo.lastFields.MembershipTierID)
	require.False(t, repo.lastFields.MembershipTierName)
}

func TestAdminService_UpdateUser_MembershipReEnableKeepsManualTier(t *testing.T) {
	manualTier := int64(2)
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 10, MembershipTierID: &manualTier, MembershipTierName: "Gold", MembershipTierManual: true, MembershipExempt: true}
	svc, repo := newMembershipUpdateTestService(t, user, true)

	enabled := false
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipExempt: &enabled})
	require.NoError(t, err)
	require.NotNil(t, updated.MembershipTierID)
	require.Equal(t, int64(2), *updated.MembershipTierID)
	require.Equal(t, "Gold", updated.MembershipTierName)
	require.False(t, repo.lastFields.MembershipTierID)
	require.False(t, repo.lastFields.MembershipTierName)
}

func TestAdminService_UpdateUser_MembershipReEnableHonorsExplicitTier(t *testing.T) {
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 10, MembershipExempt: true}
	svc, repo := newMembershipUpdateTestService(t, user, true)

	enabled := false
	explicitTier := int64(2)
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{
		MembershipExempt:    &enabled,
		MembershipTierID:    &explicitTier,
		MembershipTierIDSet: true,
	})
	require.NoError(t, err)
	require.NotNil(t, updated.MembershipTierID)
	require.Equal(t, int64(2), *updated.MembershipTierID)
	require.Equal(t, "Gold", updated.MembershipTierName)
	require.True(t, repo.lastFields.MembershipTierID)
}

func TestAdminService_UpdateUser_MembershipDisableKeepsStoredTier(t *testing.T) {
	tier := int64(1)
	user := &User{ID: 42, Email: "m@example.com", TotalRecharged: 500, MembershipTierID: &tier, MembershipTierName: "Silver"}
	svc, repo := newMembershipUpdateTestService(t, user, true)

	disabled := true
	updated, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipExempt: &disabled})
	require.NoError(t, err)
	require.True(t, updated.MembershipExempt)
	require.NotNil(t, updated.MembershipTierID)
	require.Equal(t, int64(1), *updated.MembershipTierID)
	require.Equal(t, "Silver", updated.MembershipTierName)
	require.True(t, repo.lastFields.MembershipExempt)
	require.False(t, repo.lastFields.MembershipTierID)
	require.False(t, repo.lastFields.MembershipTierName)
}
