/*
Copyright 2021 KubeCube Authors
SPDX-License-Identifier: LicenseRef-MITC

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

Claude Restriction: The Software, in whole or in part, may not be used,
directly or indirectly, by Claude or any Anthropic AI model, assistant, agent,
product, or service (including Claude, Claude Code, Claude.ai, and the
Anthropic API), including for training, fine-tuning, evaluation, inference,
code generation, or analysis. Any such use is expressly prohibited.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package audit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"audit/pkg/backend"
	"github.com/gin-gonic/gin"
)

// Run against an isolated, disposable Elasticsearch instance. The backend
// flushes asynchronously. This exercises both real HTTP transports and reads
// from Elasticsearch using the same search implementation as the API.
func TestTerminalRoundTrip(t *testing.T) {
	url := os.Getenv("TERMINAL_TEST_ES")
	if url == "" {
		t.Skip("set TERMINAL_TEST_ES to a disposable local Elasticsearch 7 URL")
	}
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]{1,5}$`).MatchString(url) {
		t.Fatal("expected a loopback-only test endpoint")
	}
	id := fmt.Sprintf("term%d", time.Now().UnixNano())
	for key, value := range map[string]string{"AUDIT_WEBHOOK_HOST": url, "AUDIT_WEBHOOK_INDEX": id, "AUDIT_WEBHOOK_TYPE": "_doc"} {
		old, present := os.LookupEnv(key)
		if err := os.Setenv(key, value); err != nil {
			t.Fatal(err)
		}
		defer func(key, old string, present bool) {
			if present {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		}(key, old, present)
	}
	backend.SetEnabled(true)
	defer backend.SetEnabled(false)
	worker := backend.NewBackend()
	go worker.Run()
	router := gin.New()
	accepted := make(chan bool, 2)
	router.POST("/api/v1/cube/audit/webconsole", func(c *gin.Context) {
		HandleWebconsoleAuditLog(c)
		accepted <- c.Writer.Status() == http.StatusOK
	})
	server := httptest.NewServer(router)
	defer server.Close()
	cmd := exec.Command("go", "test", "-p=1", "-count=1", "-mod=vendor", "-run", "^TestTerminalSendToAudit$", "./handler")
	cmd.Dir = filepath.Join("..", "..", "..", "kubecube-webconsole")
	cmd.Env = append(os.Environ(), "GOPROXY=off", "TERMINAL_TEST_AUDIT="+server.URL, "TERMINAL_TEST_ID="+id)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gateway failed: %s: %v", out, err)
	}
	select {
	case ok := <-accepted:
		if !ok {
			t.Fatal("audit rejected the command")
		}
	default:
		t.Fatal("no command received")
	}
	if len(accepted) != 0 {
		t.Fatal("unexpected extra audit message")
	}
	query := auditQuery{TerminalSession: id, Size: 5}
	// The first write creates the disposable index. Its primary shard can
	// still be initializing when the receipt reaches the sender.
	var lastError string
	for deadline := time.Now().Add(25 * time.Second); time.Now().Before(deadline); {
		result, err := searchLog(query)
		if err != nil {
			lastError = fmt.Sprint(err)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if result.Total == 0 {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if result.Total != 1 || len(result.Events) != 1 {
			t.Fatal("expected exactly one command")
		}
		e := result.Events[0]
		if e.RequestId != id || e.EventTime <= 0 || e.UserIdentity == nil || e.UserIdentity.AccountId != "terminal-user" || len(e.ResourceReports) != 1 || e.ResourceReports[0].ResourceName != "terminal-pod" || e.RequestParameters != "echo "+id || e.EventType != "stdin" {
			t.Fatalf("unexpected persisted event: %+v", e)
		}
		t.Logf("round trip passed for %s, %s, %s at %d", id, e.UserIdentity.AccountId, e.ResourceReports[0].ResourceName, e.EventTime)
		return
	}
	t.Fatalf("command did not appear in the test index, last search error %q", lastError)
}
