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

import "testing"

func TestDecide(t *testing.T) {
	cases := []struct {
		name          string
		auditDisabled bool
		hotplugES     bool
		webhook       bool
		reachable     bool
		want          bool
	}{
		{
			// The current chart has no audit hotplug entry; with no
			// destination there is nowhere to send audit events.
			name: "current chart without elasticsearch",
			want: false,
		},
		{
			name:      "current chart with an elasticsearch hotplug entry",
			hotplugES: true,
			want:      true,
		},
		{
			name:    "current chart with a webhook",
			webhook: true,
			want:    true,
		},
		{
			// The live environment runs Elasticsearch outside the chart's
			// hotplug switch. The listener must still find it.
			name:      "current chart with a reachable elasticsearch",
			reachable: true,
			want:      true,
		},
		{
			name:          "older chart disabling audit overrides elasticsearch",
			auditDisabled: true,
			hotplugES:     true,
			reachable:     true,
			want:          false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decide(tc.auditDisabled, tc.hotplugES, tc.webhook, tc.reachable); got != tc.want {
				t.Fatalf("decide(%v, %v, %v, %v) = %v, want %v",
					tc.auditDisabled, tc.hotplugES, tc.webhook, tc.reachable, got, tc.want)
			}
		})
	}
}
