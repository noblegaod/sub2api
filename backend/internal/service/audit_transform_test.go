package service

import (
	"bytes"
	"github.com/gin-gonic/gin"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditStructuralEvent(t *testing.T) {
	old := auditSocket
	defer func() { auditSocket = old }()
	auditSocket = filepath.Join(t.TempDir(), "a.sock")
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Net: "unixgram", Name: auditSocket})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Request.Header.Set("X-Audit-Trace-Id", strings.Repeat("a", 32))
	c.Set("api_key", &APIKey{ID: 7})
	BeginResponseAudit(c, []byte(`{"instructions":"PRIVATE","previous_response_id":"PRIVATE","input":[{"encrypted_content":"PRIVATE"}],"reasoning":{"effort":"high"}}`))
	recordAuditAttempt(c, &Account{ID: 1}, 0, nil, []byte(`{"input":[],"reasoning":{"effort":"medium"}}`), 200)
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 4096)
	n, _, err := conn.ReadFromUnix(buf)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf[:n], []byte("PRIVATE")) || !bytes.Contains(buf[:n], []byte(`"instructions_changed":true`)) || !bytes.Contains(buf[:n], []byte("medium")) {
		t.Fatal("trace leaks payload or missing transform")
	}
}
