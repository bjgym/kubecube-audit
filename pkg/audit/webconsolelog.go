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
	v1 "audit/pkg/backend/v1"
	"audit/pkg/utils/errcode"
	"audit/pkg/utils/response"
	"github.com/gin-gonic/gin"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"time"
)

const eventResourceWebconsole = "[Webconsole]"

type webconsoleAuditMsg struct {
	SessionID     string    `json:"session_id"`
	CreateTime    time.Time `json:"create_time"`
	PodName       string    `json:"pod_name,omitempty"`
	Namespace     string    `json:"namespace,omitempty"`
	ClusterName   string    `json:"cluster_name,omitempty"`
	Data          string    `json:"data"`
	DataType      string    `json:"data_type"` //stdin, stdout
	RemoteIP      string    `json:"remote_ip,omitempty"`
	UserAgent     string    `json:"user_agent,omitempty"`
	ContainerUser string    `json:"container_user,omitempty"`
	WebUser       string    `json:"web_user,omitempty"`
	Platform      string    `json:"platform,omitempty"`
}

// receive audit log from webconsole
func HandleWebconsoleAuditLog(c *gin.Context) {

	clog.Info("receive webconsole audit event")
	msg := &webconsoleAuditMsg{}
	if err := decodeEvent(c, &msg); err != nil || msg == nil || msg.SessionID == "" || msg.CreateTime.IsZero() || (msg.DataType != "stdin" && msg.DataType != "stdout") {
		clog.Error("unmarshal event from webconsole err: %v", err)
		response.FailReturn(c, errcode.InvalidBodyFormat)
		return
	}

	event, err := buildEvent(msg)
	if err != nil {
		response.FailReturn(c, errcode.InvalidBodyFormat)
		return
	}
	queueEvents(c, []*v1.Event{event})
}

func buildEvent(msg *webconsoleAuditMsg) (*v1.Event, error) {
	event := &v1.Event{
		EventTime: msg.CreateTime.Unix(),
		EventName: eventResourceWebconsole + " " + msg.Data,
		Description: "ClusterName: " + msg.ClusterName + ", Namespace: " + msg.Namespace +
			", ContainerUser: " + msg.ContainerUser + ", Platform: " + msg.Platform,
		SourceIpAddress:   msg.RemoteIP,
		UserAgent:         msg.UserAgent,
		RequestId:         msg.SessionID,
		RequestParameters: msg.Data,
		EventType:         msg.DataType,
		ResourceReports:   []v1.Resource{{ResourceType: "Pod", ResourceId: "", ResourceName: msg.PodName}},
		UserIdentity:      &v1.UserIdentity{AccountId: msg.WebUser},
	}
	return event, nil
}
