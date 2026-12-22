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
	"github.com/gin-gonic/gin"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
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
	if err := c.ShouldBindJSON(&eventList); err != nil {
		clog.Error("unmarshal k8s event list failed, error: %s", err)
	}

	for _, event := range eventList.Items {
		// transform K8s event to v1.event
		e := &v1.Event{
			EventTime:       event.StageTimestamp.Unix(),
			EventVersion:    "V1",
			SourceIpAddress: event.SourceIPs[0],
			RequestMethod:   event.Verb,
			ResponseStatus:  int(event.ResponseStatus.Code),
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

		clog.Info("audit event from k8s: %+v", e)

		// send event to channel
		ch := backend.GetCacheCh()
		backend.CacheEvent(ch, e)
	}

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
