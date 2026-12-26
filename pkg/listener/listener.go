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

package listener

import (
	"audit/pkg/backend"
	"audit/pkg/utils/env"
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kubecube-io/kubecube/pkg/apis"
	hotplugv1 "github.com/kubecube-io/kubecube/pkg/apis/hotplug/v1"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	toolcache "k8s.io/client-go/tools/cache"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
)

const (
	hotPlugNameCommon                 = "common"
	hotPlugComponentNameAudit         = "audit"
	hotPlugComponentEnabled           = "enabled"
	hotPlugComponentNameElasticsearch = "elasticsearch"

	// The audit Deployment is a chart component now, so the old hotplug
	// `audit` entry no longer exists. Audit is still gated on a destination:
	// the hotplug Elasticsearch status, the webhook env, or an Elasticsearch
	// answering at the configured address (the deployment can be pointed at an
	// externally managed ES that no hotplug entry describes). The probe catches
	// an ES that comes up after the Deployment started.
	esProbeInterval = 30 * time.Second
	esProbeTimeout  = 2 * time.Second
)

var (
	stateMu                     sync.Mutex
	auditExplicitlyDisabled     bool
	internalElasticSearchEnable bool
	elasticSearchReachable      bool
	queryAvailable              bool
)

func Listener() {
	refresh()
	go watchElasticsearch()

	config, err := ctrl.GetConfig()
	if err != nil {
		clog.Error("get ctrl config error: %s", err)
		return
	}

	scheme := runtime.NewScheme()
	utilruntime.Must(apis.AddToScheme(scheme))

	c, err := cache.New(config, cache.Options{Scheme: scheme})
	if err != nil {
		clog.Error("new cache error: %s", err)
		return
	}

	ctx := context.Background()
	hotPlug := &hotplugv1.Hotplug{}
	hotPlug.Name = hotPlugNameCommon
	informer, err := c.GetInformer(ctx, hotPlug)
	if err != nil {
		clog.Error("get informer error: %s", err)
		return
	}

	procFunc := func(newObj interface{}) {
		hotplug, ok := newObj.(*hotplugv1.Hotplug)
		if !ok {
			clog.Error("watch an error obj: %+v", newObj)
			return
		}
		auditDisabled := false
		hotplugES := false
		for _, component := range hotplug.Spec.Component {
			switch component.Name {
			case hotPlugComponentNameAudit:
				// Older charts declare audit in the common hotplug. A missing
				// entry means the current chart's chart-component switch is on,
				// because the Deployment only exists when that switch is.
				auditDisabled = component.Status != hotPlugComponentEnabled
			case hotPlugComponentNameElasticsearch:
				hotplugES = component.Status == hotPlugComponentEnabled
			}
		}
		stateMu.Lock()
		auditExplicitlyDisabled = auditDisabled
		internalElasticSearchEnable = hotplugES
		stateMu.Unlock()
		refresh()
	}

	informer.AddEventHandler(toolcache.ResourceEventHandlerFuncs{
		UpdateFunc: func(oldObj, newObj interface{}) {
			procFunc(newObj)
		},
		AddFunc: func(obj interface{}) {
			procFunc(obj)
		},
	})

	err = c.Start(ctx)
	if err != nil {
		clog.Error("start cache error: %s", err)
		return
	}
}

// decide reports whether audit may send. It is pure so the rules above are
// testable without a cluster: the current chart no longer declares an audit
// hotplug entry, and the destination can be a webhook or a reachable ES.
func decide(auditDisabled, hotplugES, webhook, reachable bool) bool {
	return !auditDisabled && (hotplugES || webhook || reachable)
}

func refresh() {
	stateMu.Lock()
	enabled := decide(auditExplicitlyDisabled, internalElasticSearchEnable, env.Webhook() != nil, elasticSearchReachable)
	backend.SetEnabled(enabled)
	stateMu.Unlock()
}

func Status() map[string]bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	return map[string]bool{"enabled": backend.Enabled(), "reachable": elasticSearchReachable, "queryAvailable": backend.Enabled() && queryAvailable}
}

func probeElasticsearch(path string) bool {
	target := env.ElasticSearchHost()
	if target == nil {
		return false
	}
	client := &http.Client{Timeout: esProbeTimeout}
	response, err := client.Get(strings.TrimRight(target.Host, "/") + path)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices
}

func watchElasticsearch() {
	for {
		reachable := probeElasticsearch("/_cluster/health")
		queryOK := probeElasticsearch("/" + env.ElasticSearchHost().Index + "/_search?size=0")
		stateMu.Lock()
		queryAvailable = queryOK
		changed := reachable != elasticSearchReachable
		elasticSearchReachable = reachable
		stateMu.Unlock()
		if changed {
			refresh()
		}
		time.Sleep(esProbeInterval)
	}
}
