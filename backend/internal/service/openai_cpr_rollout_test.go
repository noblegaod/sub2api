package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type cprOwnerFixture struct {
	UsageLogRepository
	owner int64
	err   error
}

func (r *cprOwnerFixture) CPRSessionOwner(context.Context, int64, int64, string) (int64, error) {
	return r.owner, r.err
}

func TestCPRRollout(t *testing.T) {
	group := int64(5)
	key := &APIKey{GroupID: &group, UserID: 4}
	r := &cprOwnerFixture{}
	s := &OpenAIGatewayService{cfg: &config.Config{}, usageLogRepo: r}
	s.cfg.Gateway.CPRSessionRollouts = []config.CPRSessionRollout{{GroupID: 5, LegacyAccountID: 10, SmartAccountID: 20, CreationMinutes: 10}}
	c, _ := newOpenAIImageGenerationControlTestContext(true, "client")
	fresh := uuid.Must(uuid.NewV7()).String()
	plain := []byte(`{"input":[{"role":"user","content":"hello"}]}`)
	history := []byte(`{"input":[{"role":"assistant","content":"past"},{"role":"user","content":"continue"}]}`)
	for _, tc := range []struct {
		name, sid   string
		body        []byte
		prior, want int64
	}{
		{"new", fresh, plain, 0, 20},
		{"desktop", fresh, []byte(`{"previous_response_id":null,"input":[{"type":"additional_tools"},{"type":"configuration_update"},{"type":"function_call_output","namespace":"agent","name":"context","output":"init"},{"role":"user","content":"hello"}]}`), 0, 20},
		{"context only", fresh, []byte(`{"input":[{"type":"configuration_update"},{"role":"developer","content":"config"}]}`), 0, 10},
		{"tool receipt", fresh, []byte(`{"input":[{"role":"user","content":"go"},{"type":"function_call_output","namespace":"agent","name":"context","output":"init","call_id":"123"}]}`), 0, 10},
		{"existing beats fresh", fresh, plain, 10, 10},
		{"old root", "01890fbb-e579-7c38-9100-000000000001", plain, 0, 10},
		{"no id", "", plain, 0, 10},
		{"unknown history", fresh, history, 0, 10},
		{"smart owner survives ageing", "01890fbb-e579-7c38-9100-000000000001", history, 20, 20},
		{"orphan tool", fresh, []byte(`{"input":[{"type":"function_call_output","call_id":"1"}]}`), 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.Request.Header.Set("session-id", tc.sid)
			r.owner = tc.prior
			ctx, err := s.WithCPRSessionRoute(context.Background(), c, key, tc.body, "")
			require.NoError(t, err)
			require.Equal(t, []int64{tc.want}, apiKeyAccountIDs(ctx))
		})
	}
	r.owner = 20
	restricted := WithAPIKeyGroupConstraint(context.Background(), &APIKey{AllowedAccountIDs: []int64{10}})
	_, err := s.WithCPRSessionRoute(restricted, c, key, plain, "")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	r.err = errors.New("owner unavailable")
	_, err = s.WithCPRSessionRoute(context.Background(), c, key, plain, "")
	require.ErrorIs(t, err, r.err)
	ctx, err := s.WithCPRSessionRoute(context.Background(), c, key, plain, "resp_owner")
	require.NoError(t, err)
	require.Empty(t, apiKeyAccountIDs(ctx))
	group = 6
	ctx, err = s.WithCPRSessionRoute(context.Background(), c, key, plain, "")
	require.NoError(t, err)
	require.Empty(t, apiKeyAccountIDs(ctx))
}
