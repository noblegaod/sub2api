package service

import (
	"context"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPRSessionHeaders(t *testing.T) {
	for _, path := range []string{"http", "passthrough", "ws"} {
		t.Run(path, func(t *testing.T) {
			svc := newOpenAIImageGenerationControlTestService(&httpUpstreamRecorder{})
			c, _ := newOpenAIImageGenerationControlTestContext(true, "client")
			ctx := c.Request.Context()
			account := newOpenAIImageGenerationControlTestAccount()
			account.Credentials["base_url"] = "https://cpr.example.test/v1"
			body := []byte(`{"model":"test","stream":true,"input":"hello"}`)
			build := func() (http.Header, error) {
				if path == "ws" {
					h, _, err := svc.buildOpenAIWSHeaders(ctx, c, account, "", OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocketV2}, true, "", "", "", "", "")
					return h, err
				}
				var req *http.Request
				var err error
				if path == "http" {
					req, err = svc.buildUpstreamRequest(ctx, c, account, body, "", true, "", true)
				} else {
					req, err = svc.buildUpstreamRequestOpenAIPassthrough(ctx, c, account, body, "")
				}
				if err != nil {
					return nil, err
				}
				return req.Header, nil
			}
			c.Request.Header.Set("session-id", "session-a")
			c.Request.Header.Set("thread-id", "child")
			c.Request.Header.Set("x-codex-parent-thread-id", "parent")
			c.Request.Header.Set("x-unrelated", "unused")
			c.Request.Header.Set("X-Sub2api-User-Id", "888")
			c.Request.Header.Set("X-Sub2api-Key-Id", "999")
			c.Set("api_key", &APIKey{ID: 7, UserID: 42})
			h, err := build()
			require.NoError(t, err)
			if path != "ws" {
				require.Empty(t, h.Get("session-id"))
				require.Empty(t, h.Get("thread-id"))
			}
			require.Empty(t, h.Get("X-Sub2api-User-Id"))
			account.Extra = map[string]any{"openai_cpr_session_headers": true}
			h, err = build()
			require.NoError(t, err)
			require.Empty(t, h.Get("X-Sub2api-User-Id"))
			account.Extra["openai_cpr_user_routing"] = true
			h, err = build()
			require.NoError(t, err)
			require.Equal(t, "42", h.Get("X-Sub2api-User-Id"))
			require.Equal(t, "7", h.Get("X-Sub2api-Key-Id"))
			c.Set("api_key", nil)
			_, err = build()
			require.ErrorContains(t, err, "CPR")
			c.Set("api_key", &APIKey{ID: 7, UserID: 42})
			h, err = build()
			require.NoError(t, err)
			require.Equal(t, "session-a", h.Get("session-id"))
			require.Equal(t, "child", h.Get("thread-id"))
			require.Equal(t, "parent", h.Get("x-codex-parent-thread-id"))
			require.Empty(t, h.Get("x-unrelated"))
			c.Request.Header.Del("session-id")
			c.Request.Header.Set("session_id", "legacy")
			h, err = build()
			require.NoError(t, err)
			require.Equal(t, "legacy", h.Get("session-id"))
			c.Request.Header.Set("session-id", "legacy")
			_, err = build()
			require.NoError(t, err)
			c.Request.Header.Set("session-id", "conflict")
			_, err = build()
			require.ErrorContains(t, err, "conflicting session-id")
			if path != "ws" {
				require.Equal(t, http.StatusBadRequest, c.Writer.Status())
			}
		})
	}
}

func TestOpenAICPRChannelAllowsNoGroupAndUsesHTTPBridge(t *testing.T) {
	account := newCodexModelsAPIKeyTestAccount("https://cpr.example.test/v1")
	account.Extra = map[string]any{
		OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true,
		"openai_responses_supported":                 false,
		"openai_apikey_responses_websockets_v2_mode": "ctx_pool",
	}
	require.False(t, shouldForwardOpenAIResponsesViaChatCompletions(account, []byte(`{"input":"hi"}`)))
	require.Equal(t, OpenAIWSIngressModeHTTPBridge, account.ResolveOpenAIResponsesWebSocketV2Mode("off"))
	require.True(t, account.IsOpenAIWSForceHTTPEnabled())
	repo := &accountRepoStubForBulkUpdate{createID: 7}
	admin := &adminServiceImpl{accountRepo: repo, groupRepo: &groupRepoStubForAdmin{
		getByIDByID: map[int64]*Group{99: {ID: 99, Platform: PlatformOpenAI}},
	}}
	input := &CreateAccountInput{Platform: account.Platform, Type: account.Type, Name: "relay", Concurrency: 1,
		Extra: account.Extra, Credentials: account.Credentials}
	created, err := admin.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Empty(t, created.GroupIDs)
	require.Empty(t, repo.bindGroupsByAccount[7])
	input.GroupIDs = []int64{99}
	direct := Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	repo.listByGroupData = map[int64][]Account{99: {direct}}
	_, err = admin.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	other := newCodexModelsAPIKeyTestAccount(account.GetOpenAIBaseURL())
	other.Extra = account.Extra
	other.Credentials["api_key"] = "different-fixture"
	repo.listByGroupData[99] = []Account{direct, *other}
	_, err = admin.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	other.Credentials["base_url"] = "https://second.example.test/v1"
	_, err = admin.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, []int64{99}, repo.bindGroupsByAccount[7])
}

func TestOpenAICPRDoesNotReplayResetOrProtocolError(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		code   string
	}{
		{"reset", 0, ""},
		{"session_required", http.StatusBadRequest, "session_id_required"},
		{"busy", http.StatusServiceUnavailable, "session_busy"},
		{"quota", http.StatusTooManyRequests, "session_quota_exhausted"},
		{"history", http.StatusBadRequest, "session_history_unavailable"},
		{"unavailable", http.StatusServiceUnavailable, "upstream_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := &openAIResetRetryUpstream{}
			if test.status == 0 {
				upstream.errors = []error{syscall.ECONNRESET}
			} else {
				upstream.responses = []*http.Response{newJSONResponse(test.status, `{"error":{"code":"`+test.code+`","type":"invalid_request_error","message":"test"}}`)}
			}
			c, rec, body, svc := newOpenAIResetRetryForward(t, upstream, nil)
			c.Set("api_key", &APIKey{ID: 7, UserID: 42})
			svc.cfg.Security.URLAllowlist.Enabled = false
			account := newOpenAIImageGenerationControlTestAccount()
			account.GroupIDs = nil
			account.Credentials["base_url"] = "https://cpr.example.test/v1"
			account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
			_, err := svc.Forward(c.Request.Context(), c, account, body)
			require.Error(t, err)
			require.Len(t, upstream.requests, 1, "forward: %v", err)
			if test.code != "" && test.code != "upstream_error" {
				require.Equal(t, test.status, rec.Code)
				require.Contains(t, rec.Body.String(), test.code)
			}
		})
	}
}

func TestOpenAICPRRouteIdentityDiagnosis(t *testing.T) {
	trace := OpsUpstreamTrace{CPR: true, Code: "session_outbound_identity_mismatch"}
	trace.PrepareForDisplay(http.StatusBadRequest)
	require.Equal(t, "identity", trace.Diagnosis)
	other := OpsUpstreamTrace{Code: trace.Code}
	other.PrepareForDisplay(http.StatusBadRequest)
	require.Empty(t, other.Diagnosis)
}

func TestOpenAICPRRouteErrorContract(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		status, want int
	}{
		{"capability", `{"error":{"code":"no_available_provider","type":"server_error","message":"The gateway cannot select a provider for this model and the requested capabilities.","extra":"private-diagnostic"}}`, 503, 400},
		{"transport", `{"error":{"code":"upstream_unavailable","type":"server_error","message":"Communication with the upstream service failed.","extra":"private-diagnostic"}}`, 502, 502},
		{"unavailable", `{"error":{"code":"no_available_provider","type":"server_error","message":"The gateway has no available provider for this request."}}`, 503, 503},
	} {
		for _, pass := range []bool{false, true} {
			name := tc.name
			if pass {
				name += "_passthrough"
			}
			t.Run(name, func(t *testing.T) {
				upstream := &openAIResetRetryUpstream{responses: []*http.Response{newJSONResponse(tc.status, tc.body)}}
				c, rec, body, svc := newOpenAIResetRetryForward(t, upstream, nil)
				c.Set("api_key", &APIKey{ID: 7, UserID: 42})
				svc.cfg.Security.URLAllowlist.Enabled = false
				account := newOpenAIImageGenerationControlTestAccount()
				account.GroupIDs = nil
				account.Credentials["base_url"] = "https://cpr.example.test/v1"
				account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true, "openai_passthrough": pass}
				_, err := svc.Forward(c.Request.Context(), c, account, body)
				require.Error(t, err)
				require.Len(t, upstream.requests, 1, "forward: %v", err)
				require.Equal(t, tc.want, rec.Code)
				require.Equal(t, tc.status, c.GetInt(OpsUpstreamStatusCodeKey))
				require.Contains(t, rec.Body.String(), extractUpstreamErrorCode([]byte(tc.body)))
				require.NotContains(t, rec.Body.String(), "private-diagnostic")
				if tc.want == 400 {
					require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
					require.Empty(t, rec.Header().Get("Retry-After"))
				} else {
					require.Equal(t, "5", rec.Header().Get("Retry-After"))
				}
			})
		}
	}
}

func TestCPRRouteErrorIsScopedAndDoesNotRestartCommittedSSE(t *testing.T) {
	c, rec, _, svc := newOpenAIResetRetryForward(t, &openAIResetRetryUpstream{}, nil)
	account := newOpenAIImageGenerationControlTestAccount()
	account.Credentials["base_url"] = "https://cpr.example.test/v1"
	body := []byte(`{"error":{"code":"no_available_provider","message":"No eligible provider is available for the requested API endpoint."}}`)
	resp := newJSONResponse(503, string(body))
	require.False(t, svc.writeCPRRouteError(c, account, resp, body))
	account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
	c.Header("Content-Type", "text/event-stream")
	c.Writer.WriteHeaderNow()
	require.True(t, svc.writeCPRRouteError(c, account, resp, body))
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), "response.failed")
	require.Contains(t, rec.Body.String(), "no_available_provider")
	require.Empty(t, rec.Header().Get("Retry-After"))
}

func TestOpenAICPRRefreshOwner(t *testing.T) {
	ctx := context.Background()
	reauth, reader, repo, _, _, _ := newReauthTestService("acct-1")
	account := reader.account
	account.Status, account.Schedulable = StatusActive, true
	account.Credentials["expires_at"] = time.Now().Add(-time.Hour).Unix()
	account.Extra = map[string]any{"openai_cpr_refresh_owner": true}
	require.False(t, account.IsSchedulable())
	require.False(t, account.IsCredentialUsableForShadow())
	refresher := &OpenAITokenRefresher{}
	require.False(t, refresher.CanRefresh(account))
	require.False(t, refresher.NeedsRefresh(account, time.Hour))
	client := &openaiOAuthClientRefreshStub{}
	oauth := NewOpenAIOAuthService(nil, client)
	_, err := oauth.RefreshAccountToken(ctx, account)
	require.ErrorContains(t, err, "CPR")
	require.Zero(t, client.refreshCalls)
	_, err = reauth.CreateTask(ctx, account.ID)
	require.ErrorContains(t, err, "CPR")
	require.Zero(t, repo.createCalls)
	repo.config = reauthEmailConfig(account.ID, "owner@example.com", "encrypted:example")
	repo.task = &OpenAIOAuthReauthTaskRecord{ID: 1, AccountID: account.ID, Status: OpenAIOAuthReauthStatusQueued, OAuthProfile: "codex"}
	claim, err := reauth.ClaimTask(ctx, "test-worker")
	require.NoError(t, err)
	require.Nil(t, claim)
	require.Equal(t, OpenAIOAuthReauthStatusFailed, repo.task.Status)
	delete(account.Extra, "openai_cpr_refresh_owner")
	account.Schedulable = false
	require.True(t, refresher.CanRefresh(account), "ordinary paused accounts still refresh")
	require.True(t, refresher.NeedsRefresh(account, time.Hour))
}

func TestOpenAICPRAdminProbeOnlyChecksFreshCatalog(t *testing.T) {
	account := newCodexModelsAPIKeyTestAccount("https://cpr.example.test/v1")
	account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
	repo := &stubOpenAIAccountRepo{accounts: []Account{*account}}
	calls := 0
	gateway := newCodexModelsAPIKeyTestService(&codexModelsHTTPUpstreamStub{do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v1/models", req.URL.Path)
		require.Empty(t, req.Header.Get("X-Sub2api-User-Id"))
		require.Equal(t, "no-cache", req.Header.Get("Cache-Control"))
		if calls == 1 {
			return ordinaryModelsUpstreamResponse(`{"data":[{"id":"model"}]}`), nil
		}
		return ordinaryModelsUpstreamResponse(`{"data":[]}`), nil
	}})
	svc := &AccountTestService{accountRepo: repo, openaiGatewayService: gateway}
	c, _ := newTestContext()
	require.NoError(t, svc.TestAccountConnection(c, account.ID, "", "", "cpr_catalog"))
	require.True(t, IsGatewayAccountTest(c.Request.Context()))
	c, _ = newTestContext()
	require.ErrorContains(t, svc.TestAccountConnection(c, account.ID, "", "", "cpr_catalog"), "empty model catalog")
	require.Equal(t, 2, calls)
}

func TestOpenAICPRAdminDefaultAndInternalCatalog(t *testing.T) {
	account := newCodexModelsAPIKeyTestAccount("http://codex-proxy-rs:8080/v1")
	account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
	repo := &stubOpenAIAccountRepo{accounts: []Account{*account}}
	calls := 0
	gateway := newCodexModelsAPIKeyTestService(&codexModelsHTTPUpstreamStub{do: func(req *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "http://codex-proxy-rs:8080/v1/models", req.URL.String())
		require.Empty(t, proxy)
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		require.Empty(t, req.Header.Get("X-Sub2api-User-Id"))
		return ordinaryModelsUpstreamResponse(`{"data":[{"id":"model"}]}`), nil
	}})
	gateway.cfg.Security.URLAllowlist.AllowCPRInternalHTTP = true
	svc := &AccountTestService{accountRepo: repo, openaiGatewayService: gateway, cfg: gateway.cfg}
	for _, mode := range []string{"", "default", "cpr_catalog"} {
		c, _ := newTestContext()
		require.NoError(t, svc.TestAccountConnection(c, account.ID, "model", "", mode, AccountTestOptions{AdminConnectivity: true}))
		require.True(t, IsGatewayAccountTest(c.Request.Context()))
	}
	// 后台模型探测不应拿目录检查冒充成功。
	c, _ := newTestContext()
	require.Error(t, svc.TestAccountConnection(c, account.ID, "model", "", AccountTestModeDefault))
	require.Equal(t, 3, calls)
}

func TestOpenAICPRInternalEndpointOnly(t *testing.T) {
	svc := newOpenAIImageGenerationControlTestService(&httpUpstreamRecorder{})
	c, _ := newOpenAIImageGenerationControlTestContext(true, "client")
	c.Set("api_key", &APIKey{ID: 7, UserID: 42})
	a := newOpenAIImageGenerationControlTestAccount()
	a.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
	a.Credentials["base_url"] = "http://codex-proxy-rs:8080/v1"
	build := func(passthrough bool) (*http.Request, error) {
		if passthrough {
			return svc.buildUpstreamRequestOpenAIPassthrough(c.Request.Context(), c, a, []byte(`{"model":"test"}`), "")
		}
		return svc.buildUpstreamRequest(c.Request.Context(), c, a, []byte(`{"model":"test"}`), "", true, "", true)
	}
	_, err := build(false)
	require.Error(t, err)
	svc.cfg.Security.URLAllowlist.AllowCPRInternalHTTP = true
	for _, pass := range []bool{false, true} {
		req, err := build(pass)
		require.NoError(t, err)
		require.Equal(t, "http://codex-proxy-rs:8080/v1/responses", req.URL.String())
		require.Equal(t, "42", req.Header.Get("X-Sub2api-User-Id"))
	}
	for _, raw := range []string{"http://codex-proxy-rs:8081/v1", "http://codex-proxy-rs:8080/v1?x=1", "http://codex-proxy-rs:8080@outside.example/v1", "http://127.0.0.1:8080/v1", "http://codex-proxy-rs:8080/other"} {
		a.Credentials["base_url"] = raw
		_, err = build(true)
		require.Error(t, err)
	}
	a.Credentials["base_url"] = "http://codex-proxy-rs:8080/v1"
	a.Extra[OpenAICPRUserRoutingKey] = false
	_, err = build(false)
	require.Error(t, err)
	a.Extra[OpenAICPRUserRoutingKey] = true
	proxy := int64(5)
	a.ProxyID = &proxy
	_, err = build(true)
	require.Error(t, err)
	a.ProxyID = nil
	svc.cfg.Security.URLAllowlist.Enabled = true
	_, err = build(false)
	require.Error(t, err)
}

func TestOpenAICPRHandshakeIsolation(t *testing.T) {
	account := newOpenAIImageGenerationControlTestAccount()
	header := make(http.Header)
	header.Set("session-id", "same-session")
	header.Set("X-Sub2api-User-Id", "42")
	header.Set("X-Sub2api-Key-Id", "7")
	expected := normalizeOpenAIWSHandshakeCompatibility(account, header)
	for _, name := range []string{"X-Sub2api-User-Id", "X-Sub2api-Key-Id"} {
		other := header.Clone()
		other.Set(name, "99")
		require.NotEqual(t, expected, normalizeOpenAIWSHandshakeCompatibility(account, other))
	}
}

func TestOpenAICPRSessionHeadersIsolation(t *testing.T) {
	c, _ := newOpenAIImageGenerationControlTestContext(true, "client")
	c.Request.Header.Set("session-id", "session-a")
	account := newOpenAIImageGenerationControlTestAccount()
	account.Extra = map[string]any{"openai_cpr_session_headers": true}
	dst := make(http.Header)
	require.NoError(t, applyOpenAICPRSessionHeaders(c, account, dst))
	require.Empty(t, dst)
	account.Credentials["base_url"] = "https://cpr.example.test/v1"
	account.Type = AccountTypeOAuth
	require.NoError(t, applyOpenAICPRSessionHeaders(c, account, dst))
	require.Empty(t, dst)
	account.Type = AccountTypeAPIKey
	dst.Set(openAIWSTurnMetadataHeader, `{"session_id":"other"}`)
	require.ErrorContains(t, applyOpenAICPRSessionHeaders(c, account, dst), "conflicting session-id")
	dst.Del(openAIWSTurnMetadataHeader)
	c.Request.Header.Add("session-id", "session-b")
	require.ErrorContains(t, applyOpenAICPRSessionHeaders(c, account, dst), "conflicting session-id")
}

func TestOpenAICPRInternalDispatchIdentity(t *testing.T) {
	account := newOpenAIImageGenerationControlTestAccount()
	account.Credentials["base_url"] = internalCPRBaseURL
	account.Extra = map[string]any{OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true}
	build := func() string {
		c, _ := newOpenAIImageGenerationControlTestContext(true, "client")
		c.Set("api_key", &APIKey{ID: 7, UserID: 42})
		dst := make(http.Header)
		dst.Set("X-Sub2api-Dispatch-Id", "client-value")
		require.NoError(t, applyOpenAICPRSessionHeaders(c, account, dst))
		id := dst.Get("X-Sub2api-Dispatch-Id")
		require.NotEmpty(t, id)
		require.NotEqual(t, "client-value", id)
		require.NoError(t, applyOpenAICPRSessionHeaders(c, account, dst))
		require.Equal(t, id, dst.Get("X-Sub2api-Dispatch-Id"))
		return id
	}
	require.NotEqual(t, build(), build())
}
