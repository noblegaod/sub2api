package service

import (
	"context"
	"strings"
)

// CPR 的历史只能由原渠道解析。在可能丢弃指针的恢复逻辑之前记住该渠道。
func (s *OpenAIGatewayService) CPRResponseOwner(ctx context.Context, groupID *int64, responseID string) (int64, error) {
	if responseID == "" || (s.schedulerSnapshot == nil && s.accountRepo == nil) {
		return 0, nil
	}
	id, err := s.getOpenAIWSStateStore().GetResponseAccount(ctx, derefGroupID(groupID), responseID)
	if err != nil || id <= 0 {
		return 0, err
	}
	owner, err := s.getSchedulableAccount(ctx, id)
	if err != nil {
		return 0, err
	}
	if owner.UsesCPRUserRouting() {
		return id, nil
	}
	return 0, nil
}

func (s *OpenAIGatewayService) HasPreviousResponseBinding(ctx context.Context, groupID *int64, previousResponseID string) bool {
	responseID := strings.TrimSpace(previousResponseID)
	if s == nil || responseID == "" {
		return false
	}
	store := s.getOpenAIWSStateStore()
	if store == nil {
		return false
	}
	accountID, err := store.GetResponseAccount(ctx, derefGroupID(groupID), responseID)
	return err == nil && accountID > 0
}
