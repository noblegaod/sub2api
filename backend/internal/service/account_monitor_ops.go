package service

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"time"
)

type MonitorOpsRepository interface {
	MonitorReport(context.Context, time.Time, time.Time) (*MonitorReport, error)
	MonitorReportDue(context.Context, string, int) (string, error)
	ClaimMonitorReport(context.Context, string, string, int) (bool, error)
	FinishMonitorReport(context.Context, string, string) error
	SyncMonitor(context.Context) error
	GetMonitorPolicy(context.Context) (MonitorPolicy, error)
	SaveMonitorPolicy(context.Context, MonitorPolicy) error
	RunMonitorGuard(context.Context) error
	ArchiveMonitor(context.Context) error
	MonitorSettings(context.Context) (MonitorSettings, error)
	MonitorJobs(context.Context, []int64, bool) (int64, error)
	MonitorHistory(context.Context, int64) (*MonitorRule, MonitorPolicy, error)
	MonitorAnalysis(context.Context, time.Duration, int64, string) (json.RawMessage, error)
}

func monitorScope(ctx context.Context) error {
	if _, ok := ObserverGroupIDs(ctx); ok {
		return ErrObserverScope
	}
	if _, ok := SubsiteTenantFromContext(ctx); ok {
		return ErrObserverScope
	}
	return nil
}

func (s *AccountMonitorService) Analysis(ctx context.Context, window time.Duration, id int64, dimension string) (json.RawMessage, error) {
	if err := monitorScope(ctx); err != nil {
		return nil, err
	}
	return s.repo.MonitorAnalysis(ctx, window, id, dimension)
}

// Runs under the scheduled-test leader lock. No probes run on the request path.
func (s *AccountMonitorService) Tick(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	if err := s.repo.SyncMonitor(ctx); err != nil {
		logger.LegacyPrintf("service.account_monitor", "503 sync: %v", err)
	}
	if err := s.repo.RunMonitorGuard(ctx); err != nil {
		logger.LegacyPrintf("service.account_monitor", "guard: %v", err)
	}
	if err := s.repo.ArchiveMonitor(ctx); err != nil {
		logger.LegacyPrintf("service.account_monitor", "history: %v", err)
	}
	if err := s.sendMonitorReport(ctx); err != nil {
		logger.LegacyPrintf("service.account_monitor", "report: %v", err)
	}
	if err := s.syncSessionRoutes(ctx); err != nil {
		logger.LegacyPrintf("service.account_monitor", "session routes: %v", err)
	}
}

type MonitorRobot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type MonitorSettings struct {
	Policy   MonitorPolicy   `json:"policy"`
	Activity json.RawMessage `json:"activity"`
	Robots   []MonitorRobot  `json:"robots"`
}

func (s *AccountMonitorService) Settings(ctx context.Context) (MonitorSettings, error) {
	if err := monitorScope(ctx); err != nil {
		return MonitorSettings{}, err
	}
	result, err := s.repo.MonitorSettings(ctx)
	if err != nil {
		return result, err
	}
	result.Robots = []MonitorRobot{}
	if s.ops != nil {
		cfg, err := s.ops.GetConfig(ctx)
		if err != nil {
			return result, err
		}
		for _, w := range cfg.Webhooks {
			if cfg.Enabled && w.Enabled && w.Provider == "wecom" && w.URLConfigured {
				name := w.ID
				if w.Name != nil {
					name = *w.Name
				}
				result.Robots = append(result.Robots, MonitorRobot{w.ID, name})
			}
		}
	}
	return result, nil
}
func (s *AccountMonitorService) Jobs(ctx context.Context, ids []int64, cancel bool) (int64, error) {
	if err := monitorScope(ctx); err != nil {
		return 0, err
	}
	if len(ids) < 1 || len(ids) > 200 {
		return 0, ErrMonitorPolicy
	}
	for _, id := range ids {
		if id <= 0 {
			return 0, ErrMonitorPolicy
		}
	}
	return s.repo.MonitorJobs(ctx, ids, cancel)
}

type MonitorHistory struct {
	Rule   *MonitorRule `json:"rule"`
	Advice string       `json:"advice"`
	Count  int          `json:"count"`
}

func (s *AccountMonitorService) History(ctx context.Context, id int64) (MonitorHistory, error) {
	if err := monitorScope(ctx); err != nil {
		return MonitorHistory{}, err
	}
	rule, p, err := s.repo.MonitorHistory(ctx, id)
	if err != nil {
		return MonitorHistory{}, err
	}
	rule.timeline(p.Fail, p.Pass)
	result := MonitorHistory{Rule: rule, Advice: "observe", Count: len(rule.Rounds)}
	if len(rule.Segments) > 0 {
		last := rule.Segments[len(rule.Segments)-1]
		if last.State == "degraded" {
			result.Advice = "degraded"
		} else if rule.Pending == nil && rule.Rounds[0].Status == "normal" && time.Since(last.Last) < 24*time.Hour && last.Last.Sub(last.Start) >= time.Duration(p.Upgrade)*24*time.Hour {
			// Do not recommend an upgrade from two widely separated observations.
			days := map[string]bool{}
			for _, v := range rule.Rounds {
				if v.At.Before(last.Start) {
					break
				}
				if v.Status == "normal" {
					days[v.At.In(monitorZone).Format(time.DateOnly)] = true
				}
			}
			if len(days) >= p.Upgrade {
				result.Advice = "upgrade"
			}
		}
	}
	rule.Rounds = rule.Rounds[:min(100, len(rule.Rounds))]
	return result, nil
}
