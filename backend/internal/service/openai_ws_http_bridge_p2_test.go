package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIWSHTTPBridgeCPRDispatchOwnership(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		cpr, handoff bool
	}{
		{"cpr_delta", "resp_first", true, false},
		{"cpr_full_input", "", true, false},
		{"ordinary_key_handoff", "resp_first", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{}
			for _, id := range []string{"resp_first", "resp_second"} {
				body := fmt.Sprintf(`data: {"type":"response.completed","response":{"id":%q,"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`, id)
				upstream.responses = append(upstream.responses, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body + "\n\n"))})
			}
			cfg := &config.Config{}
			cfg.Security.URLAllowlist.AllowCPRInternalHTTP = true
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.APIKeyEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream, cache: &stubGatewayCache{}, openaiWSResolver: NewOpenAIWSProtocolResolver(cfg)}
			a := &Account{ID: 9007, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1,
				Credentials: map[string]any{"api_key": "fixture"},
				Extra:       map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge}}
			if tc.cpr {
				a.Credentials["base_url"] = internalCPRBaseURL
				a.Extra[OpenAICPRSessionHeadersKey], a.Extra[OpenAICPRUserRoutingKey] = true, true
			}
			handedOff := false
			done := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					done <- err
					return
				}
				defer conn.CloseNow()
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = r.Clone(r.Context())
				c.Set("api_key", &APIKey{ID: 7, UserID: 42})
				first := []byte(`{"type":"response.create","model":"gpt-6.1-sol","stream":true,"store":false,"input":[{"role":"user","content":"first"}]}`)
				done <- svc.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, a, "fixture", first, &OpenAIWSIngressHooks{
					DispatchBridgeTurn: func([]byte, time.Time) { handedOff = true },
				})
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			defer client.CloseNow()
			_, _, err = client.Read(ctx)
			require.NoError(t, err)
			parent := ""
			if tc.parent != "" {
				parent = fmt.Sprintf(`"previous_response_id":%q,`, tc.parent)
			}
			second := fmt.Sprintf(`{"type":"response.create","model":"gpt-6.1-sol","stream":true,"store":false,%s"input":[{"role":"user","content":"next"}]}`, parent)
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(second)))
			_, event, readErr := client.Read(ctx)
			_ = client.CloseNow()
			select {
			case err = <-done:
			case <-ctx.Done():
				t.Fatal("bridge did not finish")
			}
			require.Equal(t, tc.handoff, handedOff, "a CPR follow-up cannot restart at turn 1")
			if tc.handoff {
				require.Len(t, upstream.requests, 1)
				return
			}
			require.NoError(t, readErr, "bridge: %v", err)
			require.Equal(t, "resp_second", gjson.GetBytes(event, "response.id").String())
			require.Len(t, upstream.requests, 2)
			key := "X-Sub2api-Dispatch-Id"
			firstID := upstream.requests[0].Header.Get(key)
			secondID := upstream.requests[1].Header.Get(key)
			require.NotEmpty(t, firstID)
			require.NotEmpty(t, secondID)
			require.NotEqual(t, firstID, secondID)
			require.Equal(t, tc.parent, gjson.GetBytes(upstream.bodies[1], "previous_response_id").String())
			require.Len(t, gjson.GetBytes(upstream.bodies[1], "input").Array(), 1)
		})
	}
}

func TestOpenAIWSHTTPBridgeRejectsUnresolvedPreviousResponseID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name         string
		priorPayload string
		terminal     string
		responseID   string
	}{
		{name: "fresh_connection"},
		{name: "mismatching_parent", priorPayload: `{"input":[{"role":"user","content":"first"}]}`, terminal: "response.completed", responseID: "resp_other"},
		{name: "empty_history", priorPayload: `{}`, terminal: "response.completed", responseID: "resp_parent"},
		{name: "missing_response_id", priorPayload: `{"input":[{"role":"user","content":"first"}]}`, terminal: "response.completed"},
		{name: "failed_parent", priorPayload: `{"input":[{"role":"user","content":"first"}]}`, terminal: "response.failed", responseID: "resp_parent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{}
			if tc.priorPayload != "" {
				body := fmt.Sprintf("data: {\"type\":%q,\"response\":{\"id\":%q,\"output\":[]}}\n\n", tc.terminal, tc.responseID)
				if tc.terminal == "response.failed" {
					body = `data: {"type":"response.failed","response":{"id":"resp_parent","output":[],"error":{"type":"invalid_request_error","code":"invalid_value","message":"invalid input"}}}` + "\n\n"
				}
				upstream.responses = append(upstream.responses, &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))})
			}
			upstream.responses = append(upstream.responses, &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_should_not_post\",\"output\":[]}}\n\n"))})
			cfg := &config.Config{}
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.APIKeyEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3
			svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream, cache: &stubGatewayCache{}, openaiWSResolver: NewOpenAIWSProtocolResolver(cfg)}
			account := &Account{
				ID: 9005, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "sk-test"},
				Extra:       map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge},
				Status:      StatusActive, Schedulable: true, Concurrency: 1,
			}
			errCh := make(chan error, 1)
			wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					errCh <- err
					return
				}
				defer func() { _ = conn.CloseNow() }()
				readCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				_, firstMessage, err := conn.Read(readCtx)
				cancel()
				if err != nil {
					errCh <- err
					return
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = r.Clone(r.Context())
				proxyErr := svc.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, account, "sk-test", firstMessage, nil)
				var closeErr *OpenAIWSClientCloseError
				if errors.As(proxyErr, &closeErr) {
					_ = conn.Close(closeErr.StatusCode(), closeErr.Reason())
				}
				errCh <- proxyErr
			}))
			defer wsServer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(wsServer.URL, "http"), nil)
			require.NoError(t, err)
			defer func() { _ = client.CloseNow() }()
			priorTurns := 0
			if tc.priorPayload != "" {
				priorTurns = 1
				priorFrame := `{"type":"response.create","model":"gpt-6.1-sol",` + strings.TrimPrefix(tc.priorPayload, "{")
				if tc.priorPayload == `{}` {
					priorFrame = `{"type":"response.create","model":"gpt-6.1-sol"}`
				}
				require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(priorFrame)))
				_, event, err := client.Read(ctx)
				require.NoError(t, err)
				require.Equal(t, tc.terminal, gjson.GetBytes(event, "type").String())
			}
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-6.1-sol","previous_response_id":"resp_parent","input":[{"role":"user","content":"delta needing parent"}]}`)))
			_, event, readErr := client.Read(ctx)
			require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(readErr), "unresolved parent must fail closed, received: %s", event)
			require.Contains(t, readErr.Error(), "previous_response_id")
			require.Contains(t, readErr.Error(), "full input")
			select {
			case proxyErr := <-errCh:
				var closeErr *OpenAIWSClientCloseError
				require.ErrorAs(t, proxyErr, &closeErr)
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for websocket bridge rejection")
			}
			require.Len(t, upstream.bodies, priorTurns, "never POST a delta whose parent cannot be reconstructed")
		})
	}

	t.Run("bound_apikey_cross_connection_turn1_allowed_but_store_false_rejected", func(t *testing.T) {
		upstream := &httpUpstreamRecorder{
			responses: []*http.Response{
				{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_next\",\"output\":[]}}\n\n")),
				},
			},
		}
		cfg := &config.Config{}
		cfg.Gateway.OpenAIWS.Enabled = true
		cfg.Gateway.OpenAIWS.APIKeyEnabled = true
		cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
		cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
		cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
		cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3
		svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream, cache: &stubGatewayCache{}, openaiWSResolver: NewOpenAIWSProtocolResolver(cfg)}
		account := &Account{
			ID: 9006, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "sk-test"},
			Extra:       map[string]any{"openai_apikey_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge},
			Status:      StatusActive, Schedulable: true, Concurrency: 1,
		}
		require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(context.Background(), 0, "resp_bound", account.ID, time.Hour))

		runTurn1 := func(frame string) (int, coderws.StatusCode) {
			wsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = conn.CloseNow() }()
				readCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				_, firstMessage, err := conn.Read(readCtx)
				cancel()
				if err != nil {
					return
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = r.Clone(r.Context())
				c.Set("api_key", &APIKey{ID: 7, UserID: 42})
				proxyErr := svc.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, account, "sk-test", firstMessage, nil)
				var closeErr *OpenAIWSClientCloseError
				if errors.As(proxyErr, &closeErr) {
					_ = conn.Close(closeErr.StatusCode(), closeErr.Reason())
				}
			}))
			defer wsServer.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(wsServer.URL, "http"), nil)
			require.NoError(t, err)
			defer func() { _ = client.CloseNow() }()
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(frame)))
			_, event, readErr := client.Read(ctx)
			if readErr != nil {
				return len(upstream.bodies), coderws.CloseStatus(readErr)
			}
			require.Equal(t, "response.completed", gjson.GetBytes(event, "type").String())
			_ = client.Close(coderws.StatusNormalClosure, "done")
			return len(upstream.bodies), coderws.StatusNormalClosure
		}

		posts, status := runTurn1(`{"type":"response.create","model":"gpt-6.1-sol","store":false,"previous_response_id":"resp_bound","input":[{"role":"user","content":"delta"}]}`)
		require.Equal(t, coderws.StatusPolicyViolation, status)
		require.Zero(t, posts)

		posts, status = runTurn1(`{"type":"response.create","model":"gpt-6.1-sol","previous_response_id":"resp_bound","input":[{"role":"user","content":"delta"}]}`)
		require.Equal(t, coderws.StatusNormalClosure, status)
		require.Equal(t, 1, posts)
		require.False(t, gjson.GetBytes(upstream.bodies[0], "previous_response_id").Exists())

		account.Credentials["base_url"] = "https://cpr.example.test/v1"
		account.Extra[OpenAICPRSessionHeadersKey] = true
		account.Extra[OpenAICPRUserRoutingKey] = true
		upstream.responses = append(upstream.responses, &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_cpr_next\",\"output\":[]}}\n\n")),
		})
		posts, status = runTurn1(`{"type":"response.create","model":"gpt-6.1-sol","previous_response_id":"resp_bound","input":[{"role":"user","content":"delta"}]}`)
		require.Equal(t, coderws.StatusNormalClosure, status)
		require.Equal(t, 2, posts)
		require.Equal(t, "resp_bound", gjson.GetBytes(upstream.bodies[1], "previous_response_id").String())
		require.Equal(t, 1, len(gjson.GetBytes(upstream.bodies[1], "input").Array()))
	})
}
