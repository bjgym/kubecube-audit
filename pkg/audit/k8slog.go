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
	"audit/pkg/utils/errcode"
	"audit/pkg/utils/response"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	"io"
	"k8s.io/apiserver/pkg/apis/audit"
	"net/http"
	"strconv"
	"strings"
)

const eventResourceK8s = "[Kubernetes]"

// receive audit log from K8s
func HandleK8sAuditLog(c *gin.Context) {

	clog.Info("receive k8s audit event list")
	eventList := &audit.EventList{}
	if err := decodeEvent(c, &eventList); err != nil || eventList == nil || eventList.Items == nil {
		response.FailReturn(c, errcode.InvalidBodyFormat)
		return
	}
	events := make([]*v1.Event, 0, len(eventList.Items))
	for _, event := range eventList.Items {
		var ip string
		var status int
		if len(event.SourceIPs) > 0 {
			ip = event.SourceIPs[0]
		}
		if event.ResponseStatus != nil {
			status = int(event.ResponseStatus.Code)
		}
		// transform K8s event to v1.event
		e := &v1.Event{
			EventTime:       event.StageTimestamp.Unix(),
			EventVersion:    "V1",
			SourceIpAddress: ip,
			RequestMethod:   event.Verb,
			ResponseStatus:  status,
			Url:             event.RequestURI,
			UserIdentity:    &v1.UserIdentity{AccountId: event.User.Username},
			UserAgent:       event.UserAgent,
			EventType:       constants.EventTypeUserWrite,
			RequestId:       string(event.AuditID),
		}
		e = getEventName(e)
		if e.ResponseStatus != http.StatusOK {
			e.ErrorCode = strconv.Itoa(e.ResponseStatus)
		}

		events = append(events, e)
	}
	queueEvents(c, events)
}

// Decode before validation. A JSON null must return a client error instead
// of passing a nil event to Gin's pointer validator.
func decodeEvent(c *gin.Context, dst interface{}) error {
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(new(interface{})) != io.EOF {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func queueEvents(c *gin.Context, events []*v1.Event) {
	if !backend.Enabled() {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": "Audit collection is disabled", "queued": 0})
		return
	}
	if !backend.Enqueue(events) {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": "Audit queue is full. Retry a smaller batch.", "queued": 0})
		return
	}
	response.SuccessReturn(c, gin.H{"message": "queued", "queued": len(events), "persistence": "pending"})
}

func getEventName(e *v1.Event) *v1.Event {
	var object string
	url := e.Url
	queryUrl := strings.Split(url, "?")[0]
	urlstrs := strings.Split(queryUrl, "/")
	for i, str := range urlstrs {
		if str == constants.K8sResourceNamespace {
			if i+2 < len(urlstrs) {
				object = urlstrs[i+2]
			} else {
				object = constants.K8sResourceNamespace
			}
			break
		}

		if str == constants.K8sResourceVersion && i+1 < len(urlstrs) && urlstrs[i+1] != constants.K8sResourceNamespace {
			object = urlstrs[i+1]
		}
	}
	e.ResourceReports = []v1.Resource{{ResourceType: object}}
	e.EventName = eventResourceK8s + " " + e.RequestMethod + " " + object
	e.Description = e.EventName
	return e
}
