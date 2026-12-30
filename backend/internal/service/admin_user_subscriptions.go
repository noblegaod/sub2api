package service

import (
	"context"
	"errors"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// createUserWithSubscriptions 同时提交用户、普通分组权限和管理员明确指定的订阅。
// 返回已开通的分组，供提交后的默认赠送逻辑排除同组续期。
func (s *adminServiceImpl) createUserWithSubscriptions(ctx context.Context, user *User, input *CreateUserInput) (map[int64]bool, error) {
	if len(input.Subscriptions) == 0 {
		return nil, s.userRepo.Create(ctx, user)
	}
	if s.entClient == nil || s.userSubRepo == nil || s.groupRepo == nil {
		return nil, errors.New("user subscription assignment requires a database and repositories")
	}

	assigned := make(map[int64]bool, len(input.Subscriptions))
	for _, item := range input.Subscriptions {
		if item.GroupID <= 0 || item.ValidityDays < 1 || item.ValidityDays > MaxValidityDays {
			return nil, infraerrors.BadRequest("INVALID_USER_SUBSCRIPTION", "Choose a subscription group and a valid duration in days")
		}
		if assigned[item.GroupID] {
			return nil, infraerrors.BadRequest("DUPLICATE_USER_SUBSCRIPTION", "Each subscription group can only be selected once")
		}
		group, err := s.groupRepo.GetByIDLite(ctx, item.GroupID)
		if err != nil {
			return nil, err
		}
		if err := s.validateSimpleModeGroupAccess(group); err != nil {
			return nil, err
		}
		if !group.IsSubscriptionType() {
			return nil, ErrGroupNotSubscriptionType
		}
		if !group.IsActive() {
			return nil, infraerrors.BadRequest("INACTIVE_SUBSCRIPTION_GROUP", "Subscription group is inactive")
		}
		assigned[item.GroupID] = true
	}

	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	txCtx := dbent.NewTxContext(ctx, tx)
	if err := s.userRepo.Create(txCtx, user); err != nil {
		return nil, err
	}
	// 新用户没有可续期的订阅或存量缓存。复用分配订阅的起止日期和操作者规则。
	for _, item := range input.Subscriptions {
		sub := newAssignedSubscription(&AssignSubscriptionInput{
			UserID:       user.ID,
			GroupID:      item.GroupID,
			ValidityDays: item.ValidityDays,
			AssignedBy:   input.ActorAdminID,
		})
		if err := s.userSubRepo.Create(txCtx, sub); err != nil {
			return nil, fmt.Errorf("assign subscription for group %d: %w", item.GroupID, err)
		}
		user.Subscriptions = append(user.Subscriptions, *sub)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return assigned, nil
}
