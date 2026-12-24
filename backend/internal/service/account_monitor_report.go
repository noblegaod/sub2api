package service

import (
	"context"
	"fmt"
	"time"
)

var monitorZone = ProfitConsumptionLocation()

type MonitorMoney struct {
	Name      string   `json:"name"`
	ChannelID int64    `json:"channel_id"`
	Requests  int64    `json:"requests"`
	Income    float64  `json:"request_income"`
	Cost      *float64 `json:"upstream_cost"`
	Profit    *float64 `json:"gross_profit"`
	Unknown   int64    `json:"unknown_cost_requests"`
}
type MonitorChannel struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Status    *string    `json:"status"`
	Provider  *string    `json:"provider"`
	Balance   *float64   `json:"balance"`
	Currency  *string    `json:"currency"`
	Observed  *time.Time `json:"observed"`
	Accounts  int        `json:"accounts"`
	Active    int        `json:"active"`
	Latency   *float64   `json:"latency"`
	Errors    int64      `json:"errors"`
	Recovered int64      `json:"recovered"`
	Failed    int64      `json:"failed"`
}
type MonitorReport struct {
	Day       string           `json:"day"`
	Summary   MonitorMoney     `json:"summary"`
	Rows      []MonitorMoney   `json:"rows"`
	Total     int              `json:"total"`
	Channels  []MonitorChannel `json:"channels"`
	Errors    int64            `json:"errors"`
	Recovered int64            `json:"recovered"`
	Failed    int64            `json:"failed"`
	Text      string           `json:"text"`
}

func monitorDollars(v *float64) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("$%.2f", *v)
}
func (r *MonitorReport) format() {
	s := r.Summary
	r.Text = fmt.Sprintf("## 运营日报 · %s（北京时间）\n请求 %d · 收入 $%.2f\n已知成本 %s · 对应毛利 %s · 成本未知 %d 次\nOpenAI 503 %d 次 · 已恢复 %d · 最终失败 %d · 未知 %d", r.Day, s.Requests, s.Income, monitorDollars(s.Cost), monitorDollars(s.Profit), s.Unknown, r.Errors, r.Recovered, r.Failed, r.Errors-r.Recovered-r.Failed)
	for _, c := range r.Channels[:min(5, len(r.Channels))] {
		r.Text += fmt.Sprintf("\n渠道 #%d · 当前启用 %d/%d · 503 失败 %d", c.ID, c.Active, c.Accounts, c.Failed)
	}
}
func (s *AccountMonitorService) Report(ctx context.Context, offset int) (*MonitorReport, error) {
	if err := monitorScope(ctx); err != nil {
		return nil, err
	}
	start, _ := ProfitConsumptionDay(time.Now())
	if offset < 0 || offset > 30 {
		return nil, ErrMonitorPolicy
	}
	from := start.AddDate(0, 0, -offset)
	until := from.AddDate(0, 0, 1)
	if offset == 0 {
		until = time.Now()
	}
	report, err := s.repo.MonitorReport(ctx, from, until)
	if err != nil {
		return nil, err
	}
	report.format()
	return report, nil
}
func (s *AccountMonitorService) monitorRobot(ctx context.Context, id string) (AccountOpsWebhook, error) {
	if s.ops != nil {
		cfg, err := s.ops.GetConfig(ctx)
		if err != nil {
			return AccountOpsWebhook{}, err
		}
		if cfg.Enabled {
			for _, w := range s.ops.currentConfig().Webhooks {
				if w.ID == id && w.Provider == "wecom" && w.Enabled && w.urlCipher != "" {
					return w, nil
				}
			}
		}
	}
	return AccountOpsWebhook{}, ErrMonitorPolicy
}
func (s *AccountMonitorService) sendMonitorReport(ctx context.Context) error {
	now := time.Now().In(monitorZone)
	day := now.AddDate(0, 0, -1).Format(time.DateOnly)
	id, err := s.repo.MonitorReportDue(ctx, day, now.Hour())
	if err != nil || id == "" {
		return err
	}
	report, err := s.Report(ctx, 1)
	if err != nil {
		return err
	}
	w, err := s.monitorRobot(ctx, id)
	if err != nil {
		return err
	}
	// Claim before delivery. An ambiguous response must never be replayed.
	ok, err := s.repo.ClaimMonitorReport(ctx, day, id, now.Hour())
	if err != nil || !ok {
		return err
	}
	sendErr := s.ops.sendRobot(ctx, w, accountOpsMessage{markdown: report.Text})
	status := "sent"
	if sendErr != nil {
		status = "failed"
	}
	if err = s.repo.FinishMonitorReport(ctx, day, status); err != nil {
		return err
	}
	if sendErr != nil {
		return fmt.Errorf("daily delivery failed for %s", day)
	}
	return nil
}
