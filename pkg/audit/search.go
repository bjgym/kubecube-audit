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
	"audit/pkg/utils/auth"
	"audit/pkg/utils/env"
	"audit/pkg/utils/errcode"
	"audit/pkg/utils/response"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/kubecube-io/kubecube/pkg/authentication/authenticators/token"
	"github.com/kubecube-io/kubecube/pkg/authorizer/rbac"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	"github.com/olivere/elastic/v7"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	exportQueryEventMaxSize = 10000
)

type auditQuery struct {
	UserName        string `form:"userName,omitempty"`
	SourceIpAddress string `form:"sourceIpAddress,omitempty"`
	ResourceName    string `form:"resourceName,omitempty"`
	EventName       string `form:"eventName,omitempty"`
	ResponseStatus  int    `form:"responseStatus,omitempty"`
	ResponseClass   string `form:"responseClass,omitempty" binding:"omitempty,oneof=success failed"`
	EventRequestID  string `form:"eventRequestId,omitempty"`
	StartTime       int64  `form:"startTime,omitempty"`
	EndTime         int64  `form:"endTime,omitempty"`
	Page            int    `form:"page,omitempty"`
	Size            int    `form:"size,omitempty"`
	SortBy          string `form:"sortBy,omitempty"`
	SortAsc         bool   `form:"sortAsc,omitempty"`

	// Agent/MCP filters. They match the optional fields of v1.Event one to
	// one, so the console can follow one session, group, receipt or tool
	// across the whole create/permission/call/approve/land chain.
	SessionUID      string `form:"sessionUID,omitempty"`
	GroupUID        string `form:"groupUID,omitempty"`
	RequestID       string `form:"requestId,omitempty"`
	TerminalSession string `form:"terminalSession,omitempty"`
	Tool            string `form:"tool,omitempty"`
}

type EsResult struct {
	Total  int64
	Events []v1.Event
}

// @Summary query audit log
// @Description query audit log from es
// @Tags audit
// @Param	query	query	auditQuery  false  "key and value for query"
// @Success 200 {object} EsResult
// @Failure 500 {object} errcode.ErrorInfo
// @Router /api/v1/cube/audit  [get]
func SearchAuditLog(c *gin.Context) {

	if !backend.Enabled() {
		response.FailReturn(c, errcode.New(&errcode.ErrorInfo{Code: http.StatusBadRequest, Message: "Audit or ElasticSearch is disabled."}))
		return
	}

	// authority check
	user := auth.GetUserFromReq(c)
	if user == "" {
		response.FailReturn(c, errcode.AuthenticateError)
		return
	}
	if !checkIsAdmin(user) {
		response.FailReturn(c, errcode.NoAuthority)
		return
	}

	var query auditQuery
	if err := c.Bind(&query); err != nil {
		clog.Error("parse search audit log param error: %s", err)
		response.FailReturn(c, errcode.InvalidBodyFormat)
		return
	}
	if query.Page < 0 {
		query.Page = 0
	}
	if query.Size <= 0 {
		query.Size = 10
	}
	// A caller that asks for the first page often omits `page` entirely, and a
	// From of (0-1)*Size is a negative offset elasticsearch answers with 400.
	// Page is one-based from here on.
	if query.Page == 0 {
		query.Page = 1
	}

	result, err := searchLog(query)
	if err != nil {
		response.FailReturn(c, err)
		return
	}
	response.SuccessReturn(c, result)
}

// @Summary export audit log
// @Description query and export audit log from es
// @Tags audit
// @Param	query	query	auditQuery  false  "key and value for query"
// @Success 200 {string} string
// @Failure 500 {object} errcode.ErrorInfo
// @Router /api/v1/cube/audit/export  [get]
func ExportAuditLog(c *gin.Context) {

	// authority check
	user, userErr := token.GetUserFromReq(c.Request)
	if userErr != nil {
		response.FailReturn(c, errcode.AuthenticateError)
		return
	}
	if !checkIsAdmin(user.Username) {
		response.FailReturn(c, errcode.NoAuthority)
		return
	}

	var query auditQuery
	if err := c.Bind(&query); err != nil {
		clog.Error("parse search audit log param error: %s", err)
		response.FailReturn(c, errcode.InvalidBodyFormat)
		return
	}
	// Exports start at the first matching row, regardless of the list page.
	query.Page = 1
	query.Size = exportQueryEventMaxSize

	result, err := searchLog(query)
	if err != nil {
		response.FailReturn(c, err)
		return
	}
	writeExport(c, result)
}

func writeExport(c *gin.Context, result EsResult) {
	count := len(result.Events)
	truncated := result.Total > int64(count)
	c.Header("X-Audit-Total", strconv.FormatInt(result.Total, 10))
	c.Header("X-Audit-Exported", strconv.Itoa(count))
	c.Header("X-Audit-Truncated", strconv.FormatBool(truncated))
	if c.Query("preview") == "true" {
		msg := ""
		if truncated {
			msg = "Narrow the time range or export separate batches."
		}
		response.SuccessReturn(c, gin.H{"total": result.Total, "exported": count, "limit": exportQueryEventMaxSize, "truncated": truncated, "message": msg})
		return
	}
	dataBytes, err := writeCsv(result.Events)
	if err != nil {
		response.FailReturn(c, err)
		return
	}

	fileName := strconv.FormatInt(time.Now().Unix(), 10)
	c.Writer.Header().Set(constants.HttpHeaderContentType, constants.HttpHeaderContentTypeOctet)
	c.Writer.Header().Set(constants.HttpHeaderContentDisposition, fmt.Sprintf("attachment;filename=%s.csv", fileName))
	c.Data(http.StatusOK, "text/csv", dataBytes.Bytes())

}

func writeCsv(events []v1.Event) (bytes.Buffer, *errcode.ErrorInfo) {
	data := [][]string{
		{"eventID", "userIdentity", "time", "IPAddress", "eventName", "requestMethod", "requestParams", "statusCode", "Url",
			"sessionUID", "groupUID", "permissionUID", "requestID", "tool", "decision", "durationMs", "argsHash", "result"},
	}
	for _, event := range events {
		timef := time.Unix(event.EventTime, 0).Format("2006-01-02 15:04:05")
		var accountId string
		if event.UserIdentity == nil {
			accountId = ""
		} else {
			accountId = event.UserIdentity.AccountId
		}
		data = append(data, []string{event.RequestId, accountId, timef, event.SourceIpAddress, event.EventName, event.RequestMethod, event.RequestParameters, strconv.Itoa(event.ResponseStatus), event.Url,
			event.SessionUID, event.GroupUID, event.PermissionUID, event.RequestID, event.Tool, event.Decision, strconv.FormatInt(event.DurationMs, 10), event.ArgsHash, event.Result})
	}

	dataBytes := &bytes.Buffer{}
	dataBytes.WriteString("\xEF\xBB\xBF")
	wr := csv.NewWriter(dataBytes)

	if err := wr.WriteAll(data); err != nil {
		clog.Error("write user template file error: %s", err)
		return *dataBytes, errcode.InternalServerError
	}
	// clear
	wr.Flush()
	return *dataBytes, nil
}

// pageOffset keeps the first page at zero even when a caller leaves Page unset
// or zero; a negative From is a 400 from Elasticsearch, not an empty page.
func pageOffset(page, size int) int {
	if page < 1 {
		return 0
	}
	return (page - 1) * size
}

func searchLog(query auditQuery) (EsResult, *errcode.ErrorInfo) {

	var esResult EsResult
	// connect to es
	client, err := elastic.NewClient(elastic.SetSniff(false), elastic.SetURL(env.ElasticSearchHost().Host))
	if err != nil {
		clog.Error("connect to elasticsearch error: %s, url: %s ", err, env.ElasticSearchHost().Host)
		return esResult, errcode.InternalServerError
	}

	defer client.Stop()
	// structure filter
	boolQ := buildQuery(query)

	if query.SortBy == "" {
		query.SortBy = "EventTime"
	}

	res, err := client.Search().
		Index(env.ElasticSearchHost().Index).
		TrackTotalHits(true).
		Query(boolQ).
		From(pageOffset(query.Page, query.Size)).
		Size(query.Size).
		Sort(query.SortBy, query.SortAsc).
		Do(context.Background())
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			clog.Debug("search audit log from es error: %s", err)
			return esResult, nil
		}
		clog.Error("search audit log from es error: %s", err)
		return esResult, errcode.InternalServerError
	}

	if res != nil && res.Hits.TotalHits.Value > 0 {
		esResult.Total = res.Hits.TotalHits.Value
		for _, hit := range res.Hits.Hits {
			var event v1.Event
			err = json.Unmarshal(hit.Source, &event)
			if err != nil {
				clog.Error("json unmarshal audit log error: %s", err)
				continue
			}
			esResult.Events = append(esResult.Events, event)
		}
	} else {
		esResult.Total = 0
		clog.Debug("search audit log result from es is 0")
	}
	return esResult, nil
}

// buildQuery turns the query parameters into the elasticsearch bool query.
// Filters on exact identity (user, IP, status, session/group/permission UIDs,
// request id, tool) are filters; free-text filters (resource name, event name)
// are must-match. The agent/MCP fields are matched with MatchQuery because the
// repository ships no elasticsearch index template, so those fields get the
// dynamic text+keyword mapping and a TermQuery on the analyzed text field would
// not match.
func buildQuery(query auditQuery) *elastic.BoolQuery {
	boolQ := elastic.NewBoolQuery()

	// filter username
	if len(strings.TrimSpace(query.UserName)) > 0 {
		boolQ.Filter(elastic.NewTermQuery("UserIdentity.AccountId", query.UserName))
	}

	// filter time
	if query.EndTime > 0 && query.StartTime <= 0 {
		boolQ.Filter(elastic.NewRangeQuery("EventTime").Lte(query.EndTime))
	} else if query.EndTime <= 0 && query.StartTime > 0 {
		boolQ.Filter(elastic.NewRangeQuery("EventTime").Gte(query.StartTime))
	} else if query.EndTime > 0 && query.StartTime > 0 {
		boolQ.Filter(elastic.NewRangeQuery("EventTime").Lte(query.EndTime).Gte(query.StartTime))
	}

	// filter ip
	if len(strings.TrimSpace(query.SourceIpAddress)) > 0 {
		boolQ.Filter(elastic.NewTermQuery("SourceIpAddress", query.SourceIpAddress))
	}

	// fuzzy filter resource name
	if len(strings.TrimSpace(query.ResourceName)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("ResourceReports.ResourceName", query.ResourceName))
	}

	// fuzzy filter event name
	if len(strings.TrimSpace(query.EventName)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("EventName", query.EventName))
	}

	// filter status code
	if query.ResponseStatus > 0 {
		boolQ.Filter(elastic.NewTermQuery("ResponseStatus", query.ResponseStatus))
	}

	switch query.ResponseClass {
	case "success":
		boolQ.Filter(elastic.NewRangeQuery("ResponseStatus").Gte(200).Lt(400))
	case "failed":
		boolQ.Filter(elastic.NewRangeQuery("ResponseStatus").Gte(400))
	}
	// RequestId identifies the event. RequestID is a separate agent receipt.
	if id := strings.TrimSpace(query.EventRequestID); id != "" {
		boolQ.Filter(elastic.NewBoolQuery().Should(elastic.NewTermQuery("RequestId.keyword", id), elastic.NewTermQuery("RequestId", id)).MinimumNumberShouldMatch(1))
	}

	// filter the agent session, resource group, receipt and tool
	if strings.TrimSpace(query.TerminalSession) != "" {
		boolQ.Must(elastic.NewMatchPhraseQuery("RequestId", query.TerminalSession))
	}
	if len(strings.TrimSpace(query.SessionUID)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("SessionUID", query.SessionUID))
	}
	if len(strings.TrimSpace(query.GroupUID)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("GroupUID", query.GroupUID))
	}
	if len(strings.TrimSpace(query.RequestID)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("RequestID", query.RequestID))
	}
	if len(strings.TrimSpace(query.Tool)) > 0 {
		boolQ.Must(elastic.NewMatchQuery("Tool", query.Tool))
	}

	return boolQ
}

func checkIsAdmin(userName string) bool {
	h := rbac.NewDefaultResolver(constants.LocalCluster)
	user, err := h.GetUser(userName)
	if err != nil {
		clog.Error(err.Error())
		return false
	}

	_, clusterRoles, err := h.RolesFor(rbac.User2UserInfo(user.Name), "")
	if err != nil {
		clog.Error(err.Error())
		return false
	}
	for _, clusterRole := range clusterRoles {
		if clusterRole.Name == constants.PlatformAdmin {
			return true
		}
	}
	return false
}

func IsEnabled(c *gin.Context) {
	response.SuccessReturn(c, backend.Enabled())
}
