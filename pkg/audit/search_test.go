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
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	v1 "audit/pkg/backend/v1"
	"github.com/gin-gonic/gin"
)

// TestAuditQueryBindsAgentFilters pins the query parameter names the console and
// the acceptance script use. They must match the optional Event fields the agent
// handlers fill in, otherwise the session/tool chain is stored but not
// retrievable.
func TestAuditQueryBindsAgentFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet,
		"/api/v1/cube/audit?sessionUID=sess-7f3a&groupUID=grp-8f2c&requestId=req-5e77&tool=describe_group", nil)

	var query auditQuery
	if err := c.Bind(&query); err != nil {
		t.Fatalf("bind audit query: %v", err)
	}

	want := auditQuery{
		SessionUID: "sess-7f3a",
		GroupUID:   "grp-8f2c",
		RequestID:  "req-5e77",
		Tool:       "describe_group",
	}
	if query != want {
		t.Fatalf("bound query = %+v, want %+v", query, want)
	}
}

// TestBuildQueryAgentFilters checks that the four agent filters turn into
// MatchQuery clauses on the Event wire names. The repository ships no
// elasticsearch index template, so those fields only ever get the dynamic
// text+keyword mapping and a TermQuery would not match them.
func TestBuildQueryAgentFilters(t *testing.T) {
	q := buildQuery(auditQuery{
		SessionUID: "sess-7f3a",
		GroupUID:   "grp-8f2c",
		RequestID:  "req-5e77",
		Tool:       "describe_group",
	})

	src, err := q.Source()
	if err != nil {
		t.Fatalf("build query source: %v", err)
	}
	b, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal query source: %v", err)
	}

	for _, want := range []string{
		`{"match":{"SessionUID":{"query":"sess-7f3a"}}}`,
		`{"match":{"GroupUID":{"query":"grp-8f2c"}}}`,
		`{"match":{"RequestID":{"query":"req-5e77"}}}`,
		`{"match":{"Tool":{"query":"describe_group"}}}`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("query %s does not contain %s", b, want)
		}
	}

	// No parameter means no agent clause: otherwise the filter would match
	// nothing at all.
	emptySrc, err := buildQuery(auditQuery{}).Source()
	if err != nil {
		t.Fatalf("build empty query source: %v", err)
	}
	empty, err := json.Marshal(emptySrc)
	if err != nil {
		t.Fatalf("marshal empty query source: %v", err)
	}
	for _, name := range []string{"SessionUID", "GroupUID", "RequestID", "Tool"} {
		if strings.Contains(string(empty), name) {
			t.Errorf("empty query unexpectedly filters on %s: %s", name, empty)
		}
	}
}

// TestWriteCsvAgentColumns keeps the exported audit log aligned with the query
// filters: the CSV header carries the agent columns and every row fills them in
// the same order, so an operator who filtered by sessionUID can follow the same
// session in the export.
func TestWriteCsvAgentColumns(t *testing.T) {
	events := []v1.Event{{
		EventTime:         1732600000123,
		EventVersion:      "V1",
		EventName:         "AgentTool.Call",
		SourceIpAddress:   "10.0.0.7",
		RequestId:         "event-id",
		RequestMethod:     http.MethodPost,
		RequestParameters: `{"querystring":{},"body":"{}","header":{}}`,
		ResponseStatus:    http.StatusOK,
		Url:               "/api/v1/cube/agent/tools/describe_group",
		UserIdentity:      &v1.UserIdentity{AccountId: "agent"},
		SessionUID:        "sess-7f3a",
		GroupUID:          "grp-8f2c",
		PermissionUID:     "perm-3d91",
		RequestID:         "req-5e77",
		Tool:              "describe_group",
		Decision:          "allow",
		DurationMs:        42,
		ArgsHash:          "sha256:0a1b2c",
		Result:            "Accepted",
	}}

	buf, errInfo := writeCsv(events)
	if errInfo != nil {
		t.Fatalf("write csv: %+v", errInfo)
	}

	// writeCsv prefixes the file with a UTF-8 BOM for Excel.
	content := strings.TrimPrefix(buf.String(), "\xEF\xBB\xBF")
	records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("csv has %d records, want 2: %v", len(records), records)
	}

	wantHeader := []string{
		"eventID", "userIdentity", "time", "IPAddress", "eventName", "requestMethod", "requestParams", "statusCode", "Url",
		"sessionUID", "groupUID", "permissionUID", "requestID", "tool", "decision", "durationMs", "argsHash", "result",
	}
	if !reflect.DeepEqual(records[0], wantHeader) {
		t.Fatalf("csv header = %v, want %v", records[0], wantHeader)
	}
	if len(records[1]) != len(wantHeader) {
		t.Fatalf("csv row has %d columns, want %d: %v", len(records[1]), len(wantHeader), records[1])
	}

	wantValues := map[string]string{
		"eventID":       "event-id",
		"userIdentity":  "agent",
		"sessionUID":    "sess-7f3a",
		"groupUID":      "grp-8f2c",
		"permissionUID": "perm-3d91",
		"requestID":     "req-5e77",
		"tool":          "describe_group",
		"decision":      "allow",
		"durationMs":    "42",
		"argsHash":      "sha256:0a1b2c",
		"result":        "Accepted",
	}
	for i, name := range records[0] {
		want, ok := wantValues[name]
		if !ok {
			continue
		}
		if records[1][i] != want {
			t.Errorf("csv column %q = %q, want %q", name, records[1][i], want)
		}
	}
}

func TestPageOffset(t *testing.T) {
	cases := []struct{ page, size, want int }{
		{1, 10, 0},
		{2, 10, 10},
		{0, 10, 0},
		{-2, 10, 0},
		{1, 10000, 0},
	}
	for _, tc := range cases {
		if got := pageOffset(tc.page, tc.size); got != tc.want {
			t.Fatalf("pageOffset(%d, %d) = %d, want %d", tc.page, tc.size, got, tc.want)
		}
	}
}

func TestEventRequestAndStatusFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, category := range []string{"success", "failed", "invalid"} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/audit?eventRequestId=event-987&requestId=receipt-23&responseClass="+category, nil)
		var query auditQuery
		err := ctx.Bind(&query)
		if category == "invalid" {
			if err == nil {
				t.Fatal("invalid status class was accepted")
			}
			continue
		}
		if err != nil || query.EventRequestID != "event-987" || query.RequestID != "receipt-23" || query.ResponseClass != category {
			t.Fatalf("binding: %+v, %v", query, err)
		}
		source, err := buildQuery(query).Source()
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"RequestId.keyword", "event-987", "RequestID", "receipt-23", "ResponseStatus", "400"} {
			if !strings.Contains(string(data), part) {
				t.Errorf("missing %q in %s", part, data)
			}
		}
		if strings.Contains(string(data), "200") != (category == "success") {
			t.Errorf("incorrect class bounds: %s", data)
		}
	}
}
