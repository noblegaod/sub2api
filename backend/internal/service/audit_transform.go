package service

import (
	"crypto/sha256"
	"encoding/json"
	"net"
	"os"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

var auditSocket = os.Getenv("SUB2API_AUDIT_SOCKET")

func init() {
	// In-place upgrades can opt in via a private directory in the persistent data mount.
	if auditSocket == "" {
		if fi, err := os.Stat("/app/data/audit-events"); err == nil && fi.IsDir() && fi.Mode().Perm()&0007 == 0 {
			auditSocket = "/app/data/audit-events/trace.sock"
		}
	}
}

var auditTraceID = regexp.MustCompile("^[0-9a-f]{32}$")
var auditName = regexp.MustCompile("^[a-zA-Z0-9._:/-]{1,100}$")
var auditQueue = make(chan []byte, 128)
var auditStart sync.Once
var auditDropped atomic.Uint64

type transformShape struct {
	Model        string `json:"model"`
	Effort       string `json:"effort"`
	Input        int    `json:"input"`
	Tools        int    `json:"tools"`
	Encrypted    int    `json:"encrypted"`
	Previous     bool   `json:"previous"`
	Compact      bool   `json:"compact"`
	instructions [32]byte
}

func measureAuditShape(raw []byte) transformShape {
	var s transformShape
	fields := gjson.GetManyBytes(raw, "model", "reasoning.effort", "input", "tools.#", "previous_response_id", "instructions", "reasoning_effort")
	if auditName.MatchString(fields[0].String()) {
		s.Model = fields[0].String()
	}
	if !fields[1].Exists() {
		fields[1] = fields[6]
	}
	if auditName.MatchString(fields[1].String()) {
		s.Effort = fields[1].String()
	}
	s.Tools = int(fields[3].Int())
	s.Previous = fields[4].String() != ""
	s.instructions = sha256.Sum256([]byte(fields[5].Raw))
	if fields[2].IsArray() {
		fields[2].ForEach(func(_, item gjson.Result) bool {
			s.Input++
			if item.Get("encrypted_content").Exists() {
				s.Encrypted++
			}
			if typ := item.Get("type").String(); typ == "compaction_trigger" || typ == "compaction" {
				s.Compact = true
			}
			return true
		})
	} else if fields[2].Exists() {
		s.Input = 1
	}
	return s
}
func BeginResponseAudit(c *gin.Context, body []byte) {
	if auditSocket != "" && c != nil && auditTraceID.MatchString(c.GetHeader("X-Audit-Trace-Id")) {
		c.Set("auditInputShape", measureAuditShape(body))
	}
}
func recordAuditAttempt(c *gin.Context, account *Account, turn int, client, wire []byte, code int) {
	if auditSocket == "" || c == nil || account == nil {
		return
	}
	id := c.GetHeader("X-Audit-Trace-Id")
	key := getAPIKeyIDFromContext(c)
	if key <= 0 || !auditTraceID.MatchString(id) {
		return
	}
	original, _ := c.Get("auditInputShape")
	before, _ := original.(transformShape)
	if client != nil {
		before = measureAuditShape(client)
	}
	after := measureAuditShape(wire)
	attempt := c.GetInt("auditAttempt") + 1
	c.Set("auditAttempt", attempt)
	prev := c.GetInt64("auditAccount")
	c.Set("auditAccount", account.ID)
	facts := map[string]any{"before": before, "after": after, "instructions_changed": before.instructions != after.instructions,
		"history_detached": c.GetBool("auditDetached"), "switched": prev > 0 && prev != account.ID, "http": code}
	msg, err := json.Marshal(map[string]any{"trace": id, "turn": turn, "attempt": attempt, "account": account.ID, "key": key, "facts": facts})
	if err != nil {
		return
	}
	auditStart.Do(func() {
		go func() {
			var conn *net.UnixConn
			for data := range auditQueue {
				var e error
				if conn == nil {
					conn, e = net.DialUnix("unixgram", nil, &net.UnixAddr{Name: auditSocket, Net: "unixgram"})
				}
				if e == nil {
					conn.SetWriteDeadline(time.Now().Add(10 * time.Millisecond))
					_, e = conn.Write(data)
				}
				if e != nil {
					auditDropped.Add(1)
					if conn != nil {
						conn.Close()
						conn = nil
					}
				}
			}
		}()
	})
	select {
	case auditQueue <- msg:
	default:
		auditDropped.Add(1)
	}
}
func recordHTTPAudit(c *gin.Context, a *Account, wire []byte, respCode int) {
	recordAuditAttempt(c, a, 0, nil, wire, respCode)
}
