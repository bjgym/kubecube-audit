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

package backend

import (
	v1 "audit/pkg/backend/v1"
	"audit/pkg/utils/env"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

var cacheCh = make(chan *v1.Event, DefaultCacheCapacity)

const (
	SendTimeout          = time.Second * 3
	DefaultSendersNum    = 100
	DefaultBatchSize     = 100
	DefaultBatchInterval = time.Second * 3
	DefaultCacheCapacity = 10000
	CacheTimeout         = time.Second * 3
	MaxRetryTime         = 10
)

var (
	sendEnabled uint32
	queueMu     sync.Mutex
)

func Enabled() bool { return atomic.LoadUint32(&sendEnabled) == 1 }
func SetEnabled(on bool) {
	var v uint32
	if on {
		v = 1
	}
	atomic.StoreUint32(&sendEnabled, v)
}

type Backend struct {
	url                string
	client             http.Client
	sendTimeout        time.Duration
	getSenderTimeout   time.Duration
	senderCh           chan interface{}
	eventBatchInterval time.Duration
	cache              chan *v1.Event
	stopCh             <-chan struct{}
	eventBatchSize     int
}

func NewBackend() *Backend {

	esWebhook := env.ElasticSearchHost()
	esUrl := esWebhook.Host + "/" + esWebhook.Index + "/" + esWebhook.Type
	b := Backend{
		url:                esUrl,
		sendTimeout:        SendTimeout,
		eventBatchInterval: DefaultBatchInterval,
		eventBatchSize:     DefaultBatchSize,
		getSenderTimeout:   SendTimeout,
	}

	b.senderCh = make(chan interface{}, DefaultSendersNum)
	b.cache = cacheCh

	b.client = http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		},
		Timeout: b.sendTimeout,
	}

	return &b
}

// send event to es/webhook
func (b *Backend) sendEvents(events *v1.EventList) {

	ctx, cancel := context.WithTimeout(context.Background(), b.sendTimeout)
	defer cancel()

	stopCh := make(chan struct{})

	send := func() {
		ctx, cancel := context.WithTimeout(context.Background(), b.getSenderTimeout)
		defer cancel()

		select {
		case <-ctx.Done():
			clog.Info("get auditing event sender timeout")
			return
		case b.senderCh <- struct{}{}:
		}

		start := time.Now()
		defer func() {
			stopCh <- struct{}{}
			clog.Info("send %d auditing logs used %d", len(events.Items), time.Since(start).Milliseconds())
		}()
		retry := 0
		for _, event := range events.Items {

			bs, err := json.Marshal(event)
			if err != nil {
				clog.Error("json marshal error, %s", err)
				return
			}

			response, err := b.client.Post(b.url, "application/json", bytes.NewBuffer(bs))
			if err != nil {
				clog.Error("send audit event error, %s", err)
				retry++
				if retry >= MaxRetryTime {
					b.dealFailSend()
				}
				return
			}

			response.Body.Close()
			if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
				clog.Error("send audit event error[%d]", response.StatusCode)
				return
			}
			clog.Debug("send event %s success", event.EventName)
		}

	}

	go send()

	defer func() {
		<-b.senderCh
	}()

	select {
	case <-ctx.Done():
		clog.Info("send audit events timeout")
	case <-stopCh:
	}
}

func (b *Backend) dealFailSend() {
	clog.Info("send es fail exceed max retry times")
	b.senderCh = make(chan interface{}, DefaultSendersNum)
	b.cache = make(chan *v1.Event, DefaultCacheCapacity)
}

// get event from backend cache channel
func (b *Backend) getEvents() *v1.EventList {

	ctx, cancel := context.WithTimeout(context.Background(), b.eventBatchInterval)
	defer cancel()

	events := &v1.EventList{}
	for {
		select {
		case event := <-b.cache:
			if event == nil {
				break
			}
			events.Items = append(events.Items, *event)
			if len(events.Items) >= b.eventBatchSize {
				return events
			}
		case <-ctx.Done():
			return events
		case <-b.stopCh:
			return nil
		}
	}
}

func GetCacheCh() chan *v1.Event {
	return cacheCh
}

func (b *Backend) Run() {
	for {
		events := b.getEvents()
		if events == nil {
			break
		}

		if len(events.Items) == 0 {
			continue
		}
		if Enabled() {
			go b.sendEvents(events)
		}
	}
}

// Queue a whole request or refuse it so a retry cannot duplicate a prefix.
func Enqueue(events []*v1.Event) bool {
	queueMu.Lock()
	defer queueMu.Unlock()
	if len(events) > cap(cacheCh)-len(cacheCh) {
		return false
	}
	for _, e := range events {
		cacheCh <- e
	}
	return true
}
