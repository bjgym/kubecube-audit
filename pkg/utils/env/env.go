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

package env

import (
	"fmt"
	"os"
	"strings"
)

const (
	defaultEsHost  = "http://elasticsearch-master.elasticsearch:9200"
	defaultEsIndex = "audit"
	defaultEsType  = "logs"
	defaultPort    = "8888"
)

type EsWebhook struct {
	Host  string
	Index string
	Type  string
}

func Webhook() *EsWebhook {
	host := strings.TrimSpace(os.Getenv("AUDIT_WEBHOOK_HOST"))
	index := strings.TrimSpace(os.Getenv("AUDIT_WEBHOOK_INDEX"))
	types := strings.TrimSpace(os.Getenv("AUDIT_WEBHOOK_TYPE"))
	if host == "" || index == "" || types == "" {
		return nil
	}
	return &EsWebhook{host, index, types}
}

// Validate before starting any clients. A partial override must never
// redirect audit events to the default installation.
func Validate() error {
	keys := []string{"AUDIT_WEBHOOK_HOST", "AUDIT_WEBHOOK_INDEX", "AUDIT_WEBHOOK_TYPE"}
	var missing []string
	for _, k := range keys {
		if strings.TrimSpace(os.Getenv(k)) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 && len(missing) < len(keys) {
		return fmt.Errorf("incomplete audit destination, set %s or unset all AUDIT_WEBHOOK_* fields", strings.Join(missing, ", "))
	}
	return nil
}

func ElasticSearchHost() *EsWebhook {
	if Webhook() == nil {
		return &EsWebhook{defaultEsHost, defaultEsIndex, defaultEsType}
	} else {
		return Webhook()
	}
}

func JwtSecret() string {
	return os.Getenv("JWT_SECRET")
}

func Port() string {
	p := os.Getenv("PORT")
	if p == "" {
		return defaultPort
	}
	return p
}
