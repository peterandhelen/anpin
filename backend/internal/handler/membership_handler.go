package handler

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

type MembershipTier struct {
	ID                 int64     `json:"id"`
	Name               string    `json:"name"`
	TierKey            string    `json:"tier_key"`
	ThresholdCNY       float64   `json:"threshold_cny"`
	RechargeMultiplier float64   `json:"recharge_multiplier"`
	Icon               string    `json:"icon"`
	Color              string    `json:"color"`
	SortOrder          int       `json:"sort_order"`
	Enabled            bool      `json:"enabled"`
	Description        string    `json:"description"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type MembershipHandler struct {
	client *dbent.Client
}

type MembershipMyInfo struct {
	TotalRecharged       float64         `json:"total_recharged"`
	MembershipEnabled    bool            `json:"membership_enabled"`
	MembershipTierID     *int64          `json:"membership_tier_id"`
	MembershipTierName   string          `json:"membership_tier_name"`
	MembershipTierManual bool            `json:"membership_tier_manual"`
	MembershipExempt     bool            `json:"membership_exempt"`
	CurrentTier          *MembershipTier `json:"current_tier"`
	NextTier             *MembershipTier `json:"next_tier"`
	ProgressPercent      float64         `json:"progress_percent"`
	AmountToNextTier     float64         `json:"amount_to_next_tier"`
}

func NewMembershipHandler(client *dbent.Client) *MembershipHandler {
	return &MembershipHandler{client: client}
}

func (h *MembershipHandler) MyInfo(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not found in context")
		return
	}

	u, err := h.client.User.Get(c.Request.Context(), subject.UserID)
	if err != nil {
		response.InternalError(c, "get membership info failed")
		return
	}

	var tiers []MembershipTier
	if !u.MembershipExempt {
		tiers, err = h.listTiers(c.Request.Context(), true)
		if err != nil {
			response.InternalError(c, "list membership tiers failed")
			return
		}
	}
	response.Success(c, buildMembershipMyInfo(u.TotalRecharged, u.MembershipTierID, u.MembershipTierName, u.MembershipTierManual, u.MembershipExempt, tiers))
}

// buildMembershipMyInfo 根据用户会员字段与启用的等级列表计算 my-info 响应。
// exempt=true 表示管理员关闭了该用户的会员权限：不返回任何等级/进度信息。
func buildMembershipMyInfo(totalRecharged float64, tierID *int64, tierName string, manual, exempt bool, tiers []MembershipTier) MembershipMyInfo {
	info := MembershipMyInfo{
		TotalRecharged:       totalRecharged,
		MembershipEnabled:    !exempt,
		MembershipTierManual: manual,
		MembershipExempt:     exempt,
	}
	if exempt {
		// 会员权限关闭：current/next 为空，进度与差额为 0，等级 ID/名称置空。
		return info
	}
	info.MembershipTierID = tierID
	info.MembershipTierName = tierName
	if !manual {
		info.MembershipTierID = nil
		info.MembershipTierName = ""
	}

	manualCurrentMatched := false
	for i := range tiers {
		tier := tiers[i]
		if info.MembershipTierManual {
			if info.MembershipTierID != nil && tier.ID == *info.MembershipTierID {
				candidate := tier
				info.CurrentTier = &candidate
				manualCurrentMatched = true
			}
			if !manualCurrentMatched && (info.MembershipTierID == nil || *info.MembershipTierID <= 0) && strings.TrimSpace(info.MembershipTierName) != "" && strings.EqualFold(tier.Name, info.MembershipTierName) {
				candidate := tier
				info.CurrentTier = &candidate
				manualCurrentMatched = true
			}
			continue
		}
		if !isAutoMembershipTier(tier) {
			continue
		}
		if tier.ThresholdCNY <= info.TotalRecharged {
			if info.CurrentTier == nil || tier.ThresholdCNY > info.CurrentTier.ThresholdCNY ||
				(tier.ThresholdCNY == info.CurrentTier.ThresholdCNY && (tier.SortOrder > info.CurrentTier.SortOrder ||
					(tier.SortOrder == info.CurrentTier.SortOrder && tier.ID > info.CurrentTier.ID))) {
				candidate := tier
				info.CurrentTier = &candidate
			}
			continue
		}
		if info.NextTier == nil || tier.ThresholdCNY < info.NextTier.ThresholdCNY {
			candidate := tier
			info.NextTier = &candidate
		}
	}
	if info.MembershipTierManual && info.CurrentTier != nil {
		for i := range tiers {
			tier := tiers[i]
			if !isAutoMembershipTier(tier) {
				continue
			}
			if tier.ThresholdCNY > info.CurrentTier.ThresholdCNY {
				if info.NextTier == nil || tier.ThresholdCNY < info.NextTier.ThresholdCNY {
					candidate := tier
					info.NextTier = &candidate
				}
			}
		}
	}
	if info.CurrentTier != nil {
		info.MembershipTierID = &info.CurrentTier.ID
		info.MembershipTierName = info.CurrentTier.Name
	}
	if info.NextTier != nil {
		base := 0.0
		if info.CurrentTier != nil {
			base = info.CurrentTier.ThresholdCNY
		}
		span := info.NextTier.ThresholdCNY - base
		if span > 0 {
			info.ProgressPercent = math.Max(0, math.Min(100, (info.TotalRecharged-base)/span*100))
		}
		info.AmountToNextTier = math.Max(0, info.NextTier.ThresholdCNY-info.TotalRecharged)
	} else {
		info.ProgressPercent = 100
		info.AmountToNextTier = 0
	}
	return info
}

func isAutoMembershipTier(tier MembershipTier) bool {
	return tier.Enabled
}

func (h *MembershipHandler) ListTiers(c *gin.Context) {
	if _, ok := middleware2.GetAuthSubjectFromContext(c); !ok {
		response.Unauthorized(c, "User not found in context")
		return
	}
	tiers, err := h.listTiers(c.Request.Context(), true)
	if err != nil {
		response.InternalError(c, "list membership tiers failed")
		return
	}
	response.Success(c, tiers)
}

func (h *MembershipHandler) AdminListTiers(c *gin.Context) {
	tiers, err := h.listTiers(c.Request.Context(), false)
	if err != nil {
		response.InternalError(c, "list membership tiers failed")
		return
	}
	response.Success(c, tiers)
}

type membershipTierInput struct {
	Name               string  `json:"name" binding:"required"`
	TierKey            string  `json:"tier_key"`
	ThresholdCNY       float64 `json:"threshold_cny"`
	RechargeMultiplier float64 `json:"recharge_multiplier"`
	Icon               string  `json:"icon"`
	Color              string  `json:"color"`
	SortOrder          int     `json:"sort_order"`
	Enabled            *bool   `json:"enabled"`
	Description        string  `json:"description"`
}

func (h *MembershipHandler) AdminCreateTier(c *gin.Context) {
	var req membershipTierInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	id, err := h.upsertTier(c.Request.Context(), 0, req)
	if err != nil {
		response.InternalError(c, "create membership tier failed")
		return
	}
	response.Success(c, gin.H{"id": id})
}

func (h *MembershipHandler) AdminUpdateTier(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid membership tier ID")
		return
	}
	var req membershipTierInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if _, err := h.upsertTier(c.Request.Context(), id, req); err != nil {
		response.InternalError(c, "update membership tier failed")
		return
	}
	response.Success(c, gin.H{"id": id})
}

func (h *MembershipHandler) AdminDeleteTier(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid membership tier ID")
		return
	}
	if _, err := h.client.ExecContext(c.Request.Context(), `UPDATE membership_tiers SET enabled = false, updated_at = now() WHERE id = $1`, id); err != nil {
		response.InternalError(c, "disable membership tier failed")
		return
	}
	response.Success(c, gin.H{"id": id})
}

func (h *MembershipHandler) listTiers(ctx context.Context, enabledOnly bool) ([]MembershipTier, error) {
	query := `SELECT id, name, tier_key, threshold_cny, recharge_multiplier, icon, color, sort_order, enabled, description, created_at, updated_at FROM membership_tiers`
	if enabledOnly {
		query += ` WHERE enabled = true`
	}
	query += ` ORDER BY sort_order ASC, threshold_cny ASC, id ASC`
	rows, err := h.client.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MembershipTier{}
	for rows.Next() {
		var t MembershipTier
		if err := rows.Scan(&t.ID, &t.Name, &t.TierKey, &t.ThresholdCNY, &t.RechargeMultiplier, &t.Icon, &t.Color, &t.SortOrder, &t.Enabled, &t.Description, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (h *MembershipHandler) upsertTier(ctx context.Context, id int64, req membershipTierInput) (int64, error) {
	name := strings.TrimSpace(req.Name)
	key := strings.TrimSpace(req.TierKey)
	if id > 0 && key == "" {
		rows, err := h.client.QueryContext(ctx, `SELECT tier_key FROM membership_tiers WHERE id = $1`, id)
		if err != nil {
			return 0, fmt.Errorf("load membership tier key: %w", err)
		}
		defer rows.Close()
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return 0, fmt.Errorf("load membership tier key: %w", err)
			}
			return 0, fmt.Errorf("membership tier %d not found", id)
		}
		if err := rows.Scan(&key); err != nil {
			return 0, fmt.Errorf("scan membership tier key: %w", err)
		}
		key = strings.TrimSpace(key)
	}
	if name == "" || key == "" {
		return 0, fmt.Errorf("name and tier_key are required")
	}
	mult := req.RechargeMultiplier
	if mult <= 0 {
		mult = 1
	}
	color := strings.TrimSpace(req.Color)
	if color == "" {
		color = "#6B7280"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if id > 0 {
		_, err := h.client.ExecContext(ctx, `UPDATE membership_tiers SET name=$1, tier_key=$2, threshold_cny=$3, recharge_multiplier=$4, icon=$5, color=$6, sort_order=$7, enabled=$8, description=$9, updated_at=now() WHERE id=$10`, name, key, req.ThresholdCNY, mult, req.Icon, color, req.SortOrder, enabled, req.Description, id)
		return id, err
	}
	rows, err := h.client.QueryContext(ctx, `INSERT INTO membership_tiers (name, tier_key, threshold_cny, recharge_multiplier, icon, color, sort_order, enabled, description) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tier_key) DO UPDATE SET name=EXCLUDED.name, threshold_cny=EXCLUDED.threshold_cny, recharge_multiplier=EXCLUDED.recharge_multiplier, icon=EXCLUDED.icon, color=EXCLUDED.color, sort_order=EXCLUDED.sort_order, enabled=EXCLUDED.enabled, description=EXCLUDED.description, updated_at=now() RETURNING id`, name, key, req.ThresholdCNY, mult, req.Icon, color, req.SortOrder, enabled, req.Description)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("membership tier upsert returned no rows")
	}
	var newID int64
	if err := rows.Scan(&newID); err != nil {
		return 0, err
	}
	return newID, rows.Err()
}
