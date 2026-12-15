/*
Copyright 2021 KubeCube Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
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
)

func Listener() {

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

	go watchElasticsearch()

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
	stateMu.Unlock()
	backend.SendElasticSearch = enabled
}

func probeElasticsearch() bool {
	target := env.ElasticSearchHost()
	if target == nil {
		return false
	}
	client := &http.Client{Timeout: esProbeTimeout}
	response, err := client.Get(strings.TrimRight(target.Host, "/") + "/_cluster/health")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices
}

func watchElasticsearch() {
	for {
		reachable := probeElasticsearch()
		stateMu.Lock()
		changed := reachable != elasticSearchReachable
		elasticSearchReachable = reachable
		stateMu.Unlock()
		if changed {
			refresh()
		}
		time.Sleep(esProbeInterval)
	}
}
