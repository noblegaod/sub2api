package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCPRLinkDetectsExistingChannelsByCredential(t *testing.T) {
	digest := sha256.Sum256([]byte(t.Name()))
	link := cprGrant{Name: "example", AccountID: "a1", KeyID: "k1", Fingerprint: hex.EncodeToString(digest[:]), Concurrency: 10, ClientKey: t.Name()}
	existing := Account{ID: 42, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Name: "custom", Concurrency: 14, GroupIDs: []int64{9, 24}, Credentials: map[string]any{"base_url": internalCPRBaseURL, "api_key": t.Name()}, Extra: link.channelSettings()}
	found, err := link.match([]Account{existing})
	require.NoError(t, err)
	summary := link.describe(found)
	require.Equal(t, int64(42), summary.ChannelID)
	require.Equal(t, 14, summary.CurrentConcurrency)
	require.Equal(t, []int64{9, 24}, summary.GroupIDs)
	require.False(t, summary.NeedsSync)
	wire, err := json.Marshal(summary)
	require.NoError(t, err)
	require.NotContains(t, string(wire), t.Name())
	require.NotContains(t, string(wire), link.Fingerprint)
	_, err = link.match([]Account{existing, existing})
	require.Error(t, err)
	existing.Name = "example-cpr"
	existing.Credentials["api_key"] = "different"
	_, err = link.match([]Account{existing})
	require.Error(t, err)
}

type linkAdmin struct {
	AdminService
	channels []Account
	writes   int
}

func (a *linkAdmin) ListAccountsForSchedulerScoreFilter(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return a.channels, nil
}
func (a *linkAdmin) GetGroup(_ context.Context, id int64) (*Group, error) {
	return &Group{ID: id, Platform: PlatformOpenAI, Status: StatusActive}, nil
}
func (a *linkAdmin) CheckMixedChannelRisk(context.Context, int64, string, []int64) error { return nil }
func (a *linkAdmin) CreateAccount(_ context.Context, in *CreateAccountInput) (*Account, error) {
	a.writes++
	a.channels = append(a.channels, Account{ID: 92, Platform: in.Platform, Type: in.Type, Name: in.Name, GroupIDs: in.GroupIDs, Credentials: in.Credentials, Extra: in.Extra, Concurrency: in.Concurrency})
	return &a.channels[0], nil
}
func (a *linkAdmin) UpdateAccount(_ context.Context, _ int64, in *UpdateAccountInput) (*Account, error) {
	a.writes++
	row := &a.channels[0]
	if in.GroupIDs != nil {
		row.GroupIDs = *in.GroupIDs
	}
	if in.Concurrency != nil {
		row.Concurrency = *in.Concurrency
	}
	if in.Extra != nil {
		row.Extra = in.Extra
	}
	return row, nil
}

type linkTransport struct {
	t        *testing.T
	consumed int
}

func (tr *linkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	require.Equal(tr.t, "http://codex-proxy-rs:8080/api/sub2api/redeem", r.URL.String())
	var req struct{ Consume bool }
	require.NoError(tr.t, json.NewDecoder(r.Body).Decode(&req))
	hash := sha256.Sum256([]byte(tr.t.Name()))
	data := cprGrant{Name: "example", AccountID: "acct1", GroupName: "Original", KeyID: "key1", Fingerprint: hex.EncodeToString(hash[:]), Concurrency: 10}
	if req.Consume {
		tr.consumed++
		data.ClientKey = tr.t.Name()
	}
	body, _ := json.Marshal(map[string]any{"data": data})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func TestCPRLinkPreviewCreateThenAppendWithoutClobbering(t *testing.T) {
	original := monitorCPRClient
	transport := &linkTransport{t: t}
	monitorCPRClient = &http.Client{Transport: transport}
	t.Cleanup(func() { monitorCPRClient = original })
	ctx := context.Background()
	cfg := &config.Config{}
	admin := &linkAdmin{}
	req := CPRLinkInput{Code: strings.Repeat("x", 43)}
	_, err := ConnectCPR(ctx, cfg, admin, req)
	require.Error(t, err)
	cfg.Security.URLAllowlist.AllowCPRInternalHTTP = true
	view, err := ConnectCPR(ctx, cfg, admin, req)
	require.NoError(t, err)
	require.Equal(t, "example-cpr", view.ChannelName)
	require.Zero(t, admin.writes)
	req.Apply = true
	_, err = ConnectCPR(ctx, cfg, admin, req)
	require.Error(t, err)
	require.Zero(t, transport.consumed)
	req.GroupIDs = []int64{9}
	row, err := ConnectCPR(ctx, cfg, admin, req)
	require.NoError(t, err)
	require.Equal(t, int64(92), row.ChannelID)
	require.True(t, admin.channels[0].UsesCPRUserRouting())
	admin.channels[0].Concurrency = 14
	admin.channels[0].Credentials["model_mapping"] = map[string]any{"test": "target"}
	admin.channels[0].Extra["openai_passthrough"] = true
	req.ExistingID = row.ChannelID
	req.GroupIDs = []int64{24, 9, 24}
	row, err = ConnectCPR(ctx, cfg, admin, req)
	require.NoError(t, err)
	require.Equal(t, []int64{9, 24}, row.GroupIDs)
	require.Equal(t, 14, row.CurrentConcurrency)
	require.Equal(t, true, admin.channels[0].Extra["openai_passthrough"])
	require.Equal(t, 1, row.Mappings)
	_, err = ConnectCPR(ctx, cfg, admin, req)
	require.NoError(t, err)
	require.Equal(t, 2, admin.writes)
	req.SyncConcurrency = true
	row, err = ConnectCPR(ctx, cfg, admin, req)
	require.NoError(t, err)
	require.Equal(t, 10, row.CurrentConcurrency)
}
