//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSessionMonitorUsageAndRoutes(t *testing.T) {
	ctx := context.Background()
	user := mustCreateUser(t, integrationEntClient, &service.User{Email: uuid.NewString() + "@example.invalid"})
	key := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: user.ID})
	acc := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	billing := uuid.NewString()
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,session_id,input_tokens,cache_read_tokens,actual_cost)
 SELECT $1,$2,$3,$4::text||n,'demo','sid',40,60,1 FROM generate_series(1,2) n`, user.ID, key.ID, acc.ID, billing)
	require.NoError(t, err)
	now := time.Now()
	turn := service.NewSessionTurn(key, "sid", "demo", "/v1/responses", "", "Codex", "ws", now)
	turn.End = now
	turn.UsageRef = billing + "1"
	turn.Account = acc.ID
	turn.CPR = true
	turn.GatewayID = "req_test"
	turn.Outcome = "success"
	w := newUsageLogRepositoryWithSQL(integrationEntClient, integrationDB)
	require.NoError(t, w.SaveSessionTurn(ctx, turn))
	require.NoError(t, w.SaveSessionTurn(ctx, turn))
	r := NewAccountMonitorRepository(integrationDB)
	pending, err := r.PendingSessionRoutes(ctx)
	require.NoError(t, err)
	require.Contains(t, pending, service.PendingSessionRoute{Turn: turn.ID, GatewayID: "req_test", User: user.ID, Key: key.ID, Account: acc.ID})
	require.NoError(t, r.SaveSessionRoutes(ctx, map[string]service.SessionRoute{turn.ID: {Account: "demo", Outcome: "succeeded", Count: 1, Sent: "sent"}}))
	rows, err := r.ReadSessionRows(ctx, now.Add(-time.Minute), now.Add(time.Minute), user.ID, turn.Ref)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, int64(200), rows[0].Input+rows[1].Input)
	require.Equal(t, 2.0, rows[0].Cost+rows[1].Cost)
	require.NotNil(t, rows[0].Route)
	require.Equal(t, "demo", rows[0].Route.Account)
	group := int64(5)
	turn.Group = &group
	turn.ID = uuid.NewString()
	turn.UsageRef = ""
	require.NoError(t, w.SaveSessionTurn(ctx, turn))
	turn.ID = uuid.NewString()
	turn.Start = now.Add(time.Second)
	turn.Account = acc.ID + 1
	turn.Outcome = "rejected"
	require.NoError(t, w.SaveSessionTurn(ctx, turn))
	owner, err := w.CPRSessionOwner(ctx, user.ID, group, turn.Ref)
	require.NoError(t, err)
	require.Equal(t, acc.ID, owner)
	for _, other := range [][2]int64{{user.ID + 1, group}, {user.ID, group + 1}} {
		owner, err = w.CPRSessionOwner(ctx, other[0], other[1], turn.Ref)
		require.NoError(t, err)
		require.Zero(t, owner)
	}
}
