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
	"audit/pkg/backend"
	v1 "audit/pkg/backend/v1"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestIngestionFeedback(t *testing.T) {
	backend.SetEnabled(true)
	defer backend.SetEnabled(false)
	for _, handler := range []gin.HandlerFunc{HandleK8sAuditLog, HandleCubeAuditLog, HandleGenericAuditLog, HandleWebconsoleAuditLog} {
		for _, body := range []string{"null", "{"} {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/", strings.NewReader(body))
			handler(c)
			if rec.Code != 400 || len(backend.GetCacheCh()) != 0 {
				t.Fatalf("invalid body %s, code %d", body, rec.Code)
			}
		}
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/webconsole", strings.NewReader(`{"session_id":"s1","create_time":"2026-01-01T00:00:00Z","pod_name":"pod1","web_user":"user1","data":"echo audit-112","data_type":"stdin"}`))
	HandleWebconsoleAuditLog(c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pending") || len(backend.GetCacheCh()) != 1 {
		t.Fatal(rec.Body.String())
	}
	e := <-backend.GetCacheCh()
	if e.RequestId != "s1" || e.EventTime != 1767225600 || e.UserIdentity.AccountId != "user1" || e.ResourceReports[0].ResourceName != "pod1" || e.RequestParameters != "echo audit-112" {
		t.Fatalf("unexpected audit fields: %+v", e)
	}
	backend.SetEnabled(false)
	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	queueEvents(c, []*v1.Event{e})
	if rec.Code != 503 || len(backend.GetCacheCh()) != 0 {
		t.Fatal("disabled collector accepted event")
	}
}

func TestExportPreview(t *testing.T) {
	for _, n := range []int{0, 10000, 10001} {
		count := n
		if count > 10000 {
			count = 10000
		}
		result := EsResult{Total: int64(n), Events: make([]v1.Event, count)}
		for _, url := range []string{"/export?preview=true", "/export"} {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("GET", url, nil)
			writeExport(c, result)
			if rec.Code != 200 || rec.Header().Get("X-Audit-Total") != strconv.Itoa(n) || rec.Header().Get("X-Audit-Exported") != strconv.Itoa(count) || rec.Header().Get("X-Audit-Truncated") != strconv.FormatBool(n > count) {
				t.Fatal(rec.Header())
			}
			if url == "/export" {
				if strings.Count(rec.Body.String(), "\n") != count+1 {
					t.Fatal("unexpected CSV rows")
				}
			} else {
				var preview struct {
					Total, Exported int
					Truncated       bool
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil || preview.Total != n || preview.Exported != count || preview.Truncated != (n > count) {
					t.Fatal(rec.Body.String())
				}
			}
		}
	}
}
