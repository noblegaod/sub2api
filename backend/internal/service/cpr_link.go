package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	errors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type CPRLinkInput struct {
	Code            string  `json:"code"`
	Apply           bool    `json:"apply"`
	ExistingID      int64   `json:"existing_id"`
	GroupIDs        []int64 `json:"group_ids"`
	SyncConcurrency bool    `json:"sync_concurrency"`
}

type CPRLinkSummary struct {
	AccountID          string  `json:"account_id"`
	Name               string  `json:"name"`
	Group              string  `json:"group"`
	KeyID              string  `json:"key_id"`
	Concurrency        int     `json:"concurrency"`
	ChannelID          int64   `json:"channel_id"`
	ChannelName        string  `json:"channel_name"`
	CurrentConcurrency int     `json:"current_concurrency"`
	GroupIDs           []int64 `json:"group_ids"`
	Mappings           int     `json:"mappings"`
	NeedsSync          bool    `json:"needs_sync"`
	Status             string  `json:"status"`
	Schedulable        bool    `json:"schedulable"`
}

type cprGrant struct {
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
	GroupName   string `json:"groupName"`
	KeyID       string `json:"keyId"`
	Concurrency int    `json:"concurrency"`
	Fingerprint string `json:"fingerprint"`
	ClientKey   string `json:"clientKey"`
}

// 只允许已开启的内网 CPR；不接受前端传入的 URL，不跟随重定向。
func readCPRGrant(ctx context.Context, code string, consume bool) (cprGrant, error) {
	var result struct {
		Data cprGrant `json:"data"`
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]bool{"consume": consume})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(internalCPRBaseURL, "/v1")+"/api/sub2api/redeem", bytes.NewReader(body))
	if err != nil {
		return cprGrant{}, err
	}
	req.Header.Set("Authorization", "Bearer "+code)
	req.Header.Set("Content-Type", "application/json")
	resp, err := monitorCPRClient.Do(req)
	if err != nil {
		return cprGrant{}, errors.ServiceUnavailable("CPR_UNREACHABLE", "CPR 内网连接失败，请检查服务和容器网络。")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode >= 500 {
		return cprGrant{}, errors.ServiceUnavailable("CPR_LINK_UNAVAILABLE", "CPR 接入服务暂不可用，请核对两端版本和服务状态。")
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&result) != nil || result.Data.KeyID == "" || result.Data.AccountID == "" || result.Data.Name == "" || len(result.Data.Fingerprint) != 64 || (consume && result.Data.ClientKey == "") {
		return cprGrant{}, errors.BadRequest("CPR_LINK_EXPIRED", "接入码已失效或授权发生变化，请从 CPR 重新发起。")
	}
	return result.Data, nil
}

func (g cprGrant) channelSettings() map[string]any {
	return map[string]any{
		"cpr_source_account_id": g.AccountID, "cpr_source_key_id": g.KeyID,
		OpenAICPRSessionHeadersKey: true, OpenAICPRUserRoutingKey: true,
		"openai_responses_mode":                         "force_responses",
		"openai_apikey_responses_websockets_v2_mode":    "http_bridge",
		"openai_apikey_responses_websockets_v2_enabled": true,
	}
}

func (g cprGrant) describe(a *Account) CPRLinkSummary {
	s := CPRLinkSummary{AccountID: g.AccountID, Name: g.Name, KeyID: g.KeyID, Group: g.GroupName, Concurrency: g.Concurrency, ChannelName: g.Name + "-cpr", GroupIDs: []int64{}}
	if a != nil {
		s.ChannelID = a.ID
		s.ChannelName = a.Name
		s.GroupIDs = append(s.GroupIDs, a.GroupIDs...)
		s.CurrentConcurrency = a.Concurrency
		s.Mappings = len(a.GetModelMapping())
		s.Status = a.Status
		s.Schedulable = a.Schedulable
		for k, v := range g.channelSettings() {
			if a.Extra[k] != v {
				s.NeedsSync = true
			}
		}
	}
	return s
}

func (g cprGrant) match(accounts []Account) (*Account, error) {
	var linked *Account
	for i := range accounts {
		a := &accounts[i]
		sum := sha256.Sum256([]byte(a.GetOpenAIApiKey()))
		same := hex.EncodeToString(sum[:]) == g.Fingerprint
		if !same && !strings.EqualFold(a.Name, g.Name+"-cpr") && a.GetExtraString("cpr_source_account_id") != g.AccountID {
			continue
		}
		if !same || !isInternalCPRBaseURL(a.GetOpenAIBaseURL()) || a.ProxyID != nil || linked != nil {
			return nil, errors.Conflict("CPR_LINK_CONFLICT", "渠道名称或密钥存在冲突，请在账号管理中核对，未覆盖现有渠道。")
		}
		linked = a
	}
	return linked, nil
}

// 预览与确认都重新比对内网入口和实际密钥，绝不按名称覆盖已有渠道。
func ConnectCPR(ctx context.Context, cfg *config.Config, admin AdminService, in CPRLinkInput) (CPRLinkSummary, error) {
	var empty CPRLinkSummary
	if cfg == nil || cfg.Security.URLAllowlist.Enabled || !cfg.Security.URLAllowlist.AllowCPRInternalHTTP {
		return empty, errors.BadRequest("CPR_INTERNAL_URL_INVALID", "请先为 Sub2API 开启 CPR 内网接入。")
	}
	if len(in.Code) != 43 {
		return empty, errors.BadRequest("CPR_LINK_INVALID", "请使用 CPR 生成的五分钟接入码，不要填写 API Key。")
	}
	g, err := readCPRGrant(ctx, in.Code, false)
	if err != nil {
		return empty, err
	}
	rows, err := admin.ListAccountsForSchedulerScoreFilter(ctx, PlatformOpenAI, AccountTypeAPIKey, "", "", 0, "")
	if err != nil {
		return empty, err
	}
	current, err := g.match(rows)
	if err != nil {
		return empty, err
	}
	summary := g.describe(current)
	if !in.Apply {
		return summary, nil
	}
	if in.ExistingID != summary.ChannelID {
		return empty, errors.Conflict("CPR_LINK_CHANGED", "渠道已变化，请重新预览后再确认。")
	}
	ids := slices.Clone(summary.GroupIDs)
	for _, id := range in.GroupIDs {
		if slices.Contains(ids, id) {
			continue
		}
		group, e := admin.GetGroup(ctx, id)
		if e != nil {
			return empty, e
		}
		if group == nil || group.Platform != PlatformOpenAI || !group.IsActive() {
			return empty, errors.BadRequest("CPR_LINK_GROUP", "请选择已启用的 OpenAI 分组。")
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return empty, errors.BadRequest("CPR_LINK_GROUP", "请先选择 Sub2API 分组。")
	}
	if len(ids) != len(summary.GroupIDs) {
		if err := admin.CheckMixedChannelRisk(ctx, summary.ChannelID, PlatformOpenAI, ids); err != nil {
			return empty, err
		}
	}
	confirmed, err := readCPRGrant(ctx, in.Code, true)
	if err != nil {
		return empty, err
	}
	if g.AccountID != confirmed.AccountID || g.KeyID != confirmed.KeyID || g.Name != confirmed.Name || g.Fingerprint != confirmed.Fingerprint || g.Concurrency != confirmed.Concurrency {
		return empty, errors.Conflict("CPR_LINK_CHANGED", "CPR 账号已变化，请从 CPR 重新发起。")
	}
	var saved *Account
	if current == nil {
		disabled := false
		limit := g.Concurrency
		if limit <= 0 {
			limit = 10
		}
		saved, err = admin.CreateAccount(ctx, &CreateAccountInput{
			Name: summary.ChannelName, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": confirmed.ClientKey, "base_url": internalCPRBaseURL},
			Extra:       g.channelSettings(), GroupIDs: ids, Concurrency: limit, Priority: 1,
			ProbeEnabled: &disabled, GroupSyncEnabled: &disabled, SkipDefaultGroupBind: true,
		})
	} else {
		update := &UpdateAccountInput{}
		if len(ids) != len(summary.GroupIDs) {
			update.GroupIDs = &ids
		}
		if in.SyncConcurrency && g.Concurrency > 0 && g.Concurrency != current.Concurrency {
			update.Concurrency = &g.Concurrency
		}
		if summary.NeedsSync {
			update.Extra = maps.Clone(current.Extra)
			if update.Extra == nil {
				update.Extra = map[string]any{}
			}
			maps.Copy(update.Extra, g.channelSettings())
		}
		if update.GroupIDs == nil && update.Concurrency == nil && update.Extra == nil {
			return summary, nil
		}
		saved, err = admin.UpdateAccount(ctx, current.ID, update)
	}
	if err != nil {
		return empty, err
	}
	return g.describe(saved), nil
}
