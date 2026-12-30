//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCreateUserWithSubscriptions(t *testing.T) {
	ctx := context.Background()
	db, client := repository.UpstreamChannelsTestDatabase(t)
	users := repository.NewUserRepository(client, db)
	groups := repository.NewAdminGroupRepository(client, db)
	subs := repository.NewUserSubscriptionRepository(client)
	cfg := &config.Config{}
	settings := repository.NewSettingRepository(client)
	assignment := service.NewSubscriptionService(groups, subs, nil, client, cfg)
	t.Cleanup(assignment.Stop)
	svc := service.NewAdminService(cfg, users, groups, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		client, service.NewSettingService(settings, cfg), assignment, subs, nil, nil, nil, nil, nil, nil)
	actor, err := client.User.Create().SetEmail("operator@example.test").SetPasswordHash("fixture").SetRole(service.RoleAdmin).Save(ctx)
	require.NoError(t, err)
	group := func(name, kind, status string) int64 {
		g, err := client.Group.Create().SetName(name).SetPlatform(service.PlatformOpenAI).
			SetIsExclusive(true).SetSubscriptionType(kind).SetStatus(status).Save(ctx)
		require.NoError(t, err)
		return g.ID
	}
	first := group("first", "subscription", "active")
	second := group("second", "subscription", "active")
	standard := group("standard", "standard", "active")
	inactive := group("inactive", "subscription", "inactive")
	handler := admin.NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	router.POST("/users", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: actor.ID})
		handler.Create(c)
	})
	type grant = service.DefaultSubscriptionSetting
	create := func(email string, selected ...grant) int {
		t.Helper()
		password := uuid.NewString()
		payload, err := json.Marshal(map[string]any{
			"email": email, "password": password, "allowed_groups": []int64{standard}, "subscriptions": selected,
		})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.False(t, bytes.Contains(res.Body.Bytes(), []byte(password)))
		return res.Code
	}
	t.Run("persists membership and both terms with the assigning administrator", func(t *testing.T) {
		email := "member@example.test"
		require.Equal(t, 200, create(email, grant{GroupID: first, ValidityDays: 7}, grant{GroupID: second, ValidityDays: 90}))
		u, err := users.GetByEmail(ctx, email)
		require.NoError(t, err)
		require.Equal(t, []int64{standard}, u.AllowedGroups)
		for id, days := range map[int64]int{first: 7, second: 90} {
			sub, err := subs.GetByUserIDAndGroupID(ctx, u.ID, id)
			require.NoError(t, err)
			require.True(t, sub.IsActive())
			require.Equal(t, &actor.ID, sub.AssignedBy)
			require.WithinDuration(t, sub.StartsAt.AddDate(0, 0, days), sub.ExpiresAt, time.Second)
		}
	})

	for _, tc := range []struct {
		name string
		id   int64
		days int
	}{
		{"standard", standard, 30},
		{"inactive", inactive, 30},
		{"duplicate", first, 1},
		{"missing", 0, 7},
		{"zero", second, 0},
		{"excessive", second, 36501},
	} {
		t.Run(tc.name, func(t *testing.T) {
			email := tc.name + "@example.test"
			require.Equal(t, http.StatusBadRequest, create(email, grant{GroupID: first, ValidityDays: 7}, grant{GroupID: tc.id, ValidityDays: tc.days}))
			_, err := users.GetByEmail(ctx, email)
			require.ErrorIs(t, err, service.ErrUserNotFound)
		})
	}

	t.Run("failure writing the second grant leaves no user or first grant", func(t *testing.T) {
		blocked := group("write-error", "subscription", "active")
		_, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE user_subscriptions ADD CONSTRAINT test_failed_grant CHECK (group_id <> %d)", blocked))
		require.NoError(t, err)
		before, err := client.UserSubscription.Query().Count(ctx)
		require.NoError(t, err)
		email := "rollback@example.test"
		require.GreaterOrEqual(t, create(email, grant{GroupID: first, ValidityDays: 1}, grant{GroupID: blocked, ValidityDays: 1}), 400)
		_, err = users.GetByEmail(ctx, email)
		require.ErrorIs(t, err, service.ErrUserNotFound)
		after, err := client.UserSubscription.Query().Count(ctx)
		require.NoError(t, err)
		require.Equal(t, before, after)
	})

	t.Run("explicit duration wins over defaults without dropping unrelated grants", func(t *testing.T) {
		defaults, err := json.Marshal([]grant{{GroupID: first, ValidityDays: 30}, {GroupID: second, ValidityDays: 14}})
		require.NoError(t, err)
		require.NoError(t, settings.Set(ctx, service.SettingKeyDefaultSubscriptions, string(defaults)))
		email := "overlap@example.test"
		require.Equal(t, http.StatusOK, create(email, grant{GroupID: first, ValidityDays: 1}))
		u, err := users.GetByEmail(ctx, email)
		require.NoError(t, err)
		for id, days := range map[int64]int{first: 1, second: 14} {
			sub, err := subs.GetByUserIDAndGroupID(ctx, u.ID, id)
			require.NoError(t, err)
			require.WithinDuration(t, sub.StartsAt.AddDate(0, 0, days), sub.ExpiresAt, time.Second)
		}
	})
}
