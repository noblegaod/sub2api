package admin

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var opsReportKeyPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func applyOpsErrorReportFilters(c *gin.Context, f *service.OpsErrorLogFilter) error {
	for _, field := range []struct {
		name string
		dest *string
	}{{"report_key", &f.ReportKey}, {"reason_key", &f.ReasonKey}} {
		if value := c.Query(field.name); value != "" {
			if !opsReportKeyPattern.MatchString(value) {
				return fmt.Errorf("invalid %s", field.name)
			}
			*field.dest = value
		}
	}
	if code := c.Query("error_code"); code != "" {
		if service.OpsReportMachineCode(code) != code {
			return fmt.Errorf("invalid error_code")
		}
		f.ErrorCode = code
	}
	for _, field := range []struct {
		name string
		dest **int
	}{{"client_status", &f.ClientStatus}, {"upstream_status", &f.UpstreamStatus}} {
		if value, ok := c.GetQuery(field.name); ok {
			status, err := strconv.Atoi(value)
			if err != nil || (status != 0 && (status < 100 || status > 599)) {
				return fmt.Errorf("invalid %s", field.name)
			}
			*field.dest = &status
		}
	}
	if mode := c.Query("report_balance_mode"); mode != "" {
		if !f.UsageInsights || (mode != "hide" && mode != "collapse" && mode != "all") || strings.TrimSpace(c.Query("start_time")) == "" || strings.TrimSpace(c.Query("end_time")) == "" {
			return fmt.Errorf("report balance mode requires a fixed admin report window")
		}
		f.ReportBalanceMode = mode
	}
	return nil
}

func applyOpsUpstreamTraceFilters(c *gin.Context, f *service.OpsErrorLogFilter) error {
	f.StatusCodesOther = c.Query("status_codes_other") == "1"
	mode := c.Query("trace_mode")
	switch mode {
	case "grouped":
		f.CollapseRepeats = true
	case "events":
		id, err := strconv.ParseInt(c.Query("repeat_of"), 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("invalid repeat_of")
		}
		f.RepeatOf = id
	case "raw", "":
	default:
		return fmt.Errorf("invalid trace_mode")
	}
	f.UpstreamTrace = mode != ""
	bucket := c.Query("lifecycle_bucket")
	if bucket == "" {
		return nil
	}
	switch bucket {
	case "all", "401", "403", "429", "503", "5xx", "other":
	default:
		return fmt.Errorf("invalid lifecycle_bucket")
	}
	if f.AccountID == nil || *f.AccountID <= 0 {
		return fmt.Errorf("account_id is required for lifecycle errors")
	}
	start, end, err := parseLifecycleDateBounds(c.Query("start_date"), c.Query("end_date"))
	if err != nil {
		return err
	}
	if c.Query("lifecycle_all") == "1" {
		if start != nil || end != nil {
			return fmt.Errorf("conflicting lifecycle dates")
		}
	} else if start == nil || end == nil {
		return fmt.Errorf("lifecycle start_date and end_date are required")
	} else {
		exclusive := end.AddDate(0, 0, 1)
		end = &exclusive
	}
	// Raw provider ownership, business exclusions and failed-only semantics
	// are defined by the lifecycle rollup, not the Ops effective classifiers.
	f.StartTime, f.EndTime = start, end
	f.LifecycleBucket = bucket
	f.Owner, f.View = "", "all"
	f.ErrorPhasesAny, f.IncludeRecoveredUpstream = nil, false
	return nil
}
