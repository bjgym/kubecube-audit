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

package v1

import (
	"encoding/json"
	"reflect"
	"testing"
)

// agentEventFields is the optional agent/MCP field block of Event. It is the
// contract with KubeCube/pkg/apiserver/middlewares/audit/event.go: both sides
// declare the same names and types, neither side has json tags, and the event
// travels as JSON, so the wire name of a field is its Go field name.
// KubeCube/pkg/apiserver/middlewares/audit/event_test.go asserts the same table
// from the encoding side; changing one side alone must fail one of the two
// tests.
var agentEventFields = map[string]reflect.Type{
	"SessionUID":    reflect.TypeOf(""),
	"GroupUID":      reflect.TypeOf(""),
	"PermissionUID": reflect.TypeOf(""),
	"RequestID":     reflect.TypeOf(""),
	"Tool":          reflect.TypeOf(""),
	"Decision":      reflect.TypeOf(""),
	"DurationMs":    reflect.TypeOf(int64(0)),
	"ArgsHash":      reflect.TypeOf(""),
	"Result":        reflect.TypeOf(""),
}

// cubeAuditEventJSON is one audit event exactly as cube's audit middleware
// marshals it for an AgentTool.Call of the describe_group tool inside agent
// session sess-7f3a. It is kept as a literal because this module consumes the
// released github.com/kubecube-io/kubecube module and cannot import cube's
// in-tree audit middleware package; the field names below are cube's Go field
// names, which are also its JSON wire names.
const cubeAuditEventJSON = `{
	"EventTime": 1732600000123,
	"EventVersion": "V1",
	"EventName": "AgentTool.Call",
	"Description": "AgentTool.Call",
	"SourceIpAddress": "10.0.0.7",
	"UserAgent": "MCP",
	"RequestId": "2f1c4b1e-6a4b-4b8e-9a54-0d6a1f3c2e11",
	"RequestMethod": "POST",
	"RequestParameters": "{\"querystring\":{},\"body\":\"{}\",\"header\":{}}",
	"ResponseStatus": 200,
	"ResponseElements": "{\"decision\":\"allow\"}",
	"EventType": "userWrite",
	"ResourceReports": [{"ResourceType": "agenttool", "ResourceId": "", "ResourceName": "describe_group"}],
	"ErrorCode": "",
	"ErrorMessage": "",
	"Url": "/api/v1/cube/agent/tools/describe_group",
	"UserIdentity": {"AccountId": "agent"},
	"ApiAction": "",
	"ApiVersion": "",
	"EventSource": "kubecube",
	"SessionUID": "sess-7f3a",
	"GroupUID": "grp-8f2c",
	"PermissionUID": "perm-3d91",
	"RequestID": "req-5e77",
	"Tool": "describe_group",
	"Decision": "allow",
	"DurationMs": 42,
	"ArgsHash": "sha256:0a1b2c",
	"Result": "Accepted"
}`

// TestEventUnmarshalCubeEvent keeps the whole agent/MCP block when an event
// produced by cube is decoded: the fields survive the cube marshal -> audit
// unmarshal hop instead of being dropped while the record is stored in
// Elasticsearch.
func TestEventUnmarshalCubeEvent(t *testing.T) {
	var e Event
	if err := json.Unmarshal([]byte(cubeAuditEventJSON), &e); err != nil {
		t.Fatalf("unmarshal cube event: %v", err)
	}

	want := Event{
		EventTime:         1732600000123,
		EventVersion:      "V1",
		EventName:         "AgentTool.Call",
		Description:       "AgentTool.Call",
		SourceIpAddress:   "10.0.0.7",
		UserAgent:         "MCP",
		RequestId:         "2f1c4b1e-6a4b-4b8e-9a54-0d6a1f3c2e11",
		RequestMethod:     "POST",
		RequestParameters: `{"querystring":{},"body":"{}","header":{}}`,
		ResponseStatus:    200,
		ResponseElements:  `{"decision":"allow"}`,
		EventType:         "userWrite",
		ResourceReports:   []Resource{{ResourceType: "agenttool", ResourceName: "describe_group"}},
		Url:               "/api/v1/cube/agent/tools/describe_group",
		UserIdentity:      &UserIdentity{AccountId: "agent"},
		EventSource:       "kubecube",
		SessionUID:        "sess-7f3a",
		GroupUID:          "grp-8f2c",
		PermissionUID:     "perm-3d91",
		RequestID:         "req-5e77",
		Tool:              "describe_group",
		Decision:          "allow",
		DurationMs:        42,
		ArgsHash:          "sha256:0a1b2c",
		Result:            "Accepted",
	}

	if !reflect.DeepEqual(e, want) {
		t.Fatalf("unmarshalled event = %+v, want %+v", e, want)
	}

	// The shared agent fields must be exactly the fields cube sends.
	got := map[string]interface{}{}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("re-marshal event: %v", err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal re-marshalled event: %v", err)
	}
	for name, wantValue := range map[string]interface{}{
		"SessionUID":    "sess-7f3a",
		"GroupUID":      "grp-8f2c",
		"PermissionUID": "perm-3d91",
		"RequestID":     "req-5e77",
		"Tool":          "describe_group",
		"Decision":      "allow",
		"DurationMs":    float64(42),
		"ArgsHash":      "sha256:0a1b2c",
		"Result":        "Accepted",
	} {
		gotValue, ok := got[name]
		if !ok {
			t.Errorf("stored event has no %q key; the event would lose it in Elasticsearch", name)
			continue
		}
		if gotValue != wantValue {
			t.Errorf("stored event[%q] = %v, want %v", name, gotValue, wantValue)
		}
	}
}

// TestEventAgentFieldTypes pins the name and type of every agent/MCP field so
// the decoding side can never silently diverge from cube's encoding side.
func TestEventAgentFieldTypes(t *testing.T) {
	eventType := reflect.TypeOf(Event{})

	for name, want := range agentEventFields {
		field, ok := eventType.FieldByName(name)
		if !ok {
			t.Errorf("Event is missing the agent field %q", name)
			continue
		}
		if field.Type != want {
			t.Errorf("Event.%s has type %v, want %v", name, field.Type, want)
		}
		if tag := field.Tag.Get("json"); tag != "" {
			t.Errorf("Event.%s has json tag %q, want no json tag", name, tag)
		}
	}
}
