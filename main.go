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

package main

import (
	"flag"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/kubecube-io/kubecube/pkg/clients"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"github.com/swaggo/gin-swagger"
	"github.com/swaggo/gin-swagger/swaggerFiles"

	"audit/pkg/audit"
	"audit/pkg/backend"
	"audit/pkg/healthz"
	"audit/pkg/listener"
	"audit/pkg/utils/env"
)

const apiPathAuditRoot = "/api/v1/cube/audit"

// @title Swagger KubeCube-Audit API
// @version 1.0
// @description This is KubeCube-Audit api documentation.
func main() {

	logLevel := flag.String("log-level", "info", "log level")
	flag.Parse()
	if err := env.Validate(); err != nil {
		log.Fatal(err)
	}
	clients.InitCubeClientSetWithOpts(nil)
	clog.InitCubeLoggerWithOpts(&clog.Config{
		LogLevel:        *logLevel,
		StacktraceLevel: "error",
	})

	go listener.Listener()

	router := gin.Default()
	router.GET("/healthz", healthz.HealthyCheck)

	url := ginSwagger.URL("/swagger/doc.json") // The url pointing to API definition
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, url))

	router.GET(apiPathAuditRoot+"/enabled", audit.IsEnabled)
	router.GET(apiPathAuditRoot+"/status", func(c *gin.Context) { c.JSON(200, listener.Status()) })
	router.POST(apiPathAuditRoot+"/k8s", audit.HandleK8sAuditLog)
	router.POST(apiPathAuditRoot+"/cube", audit.HandleCubeAuditLog)
	router.POST(apiPathAuditRoot+"/webconsole", audit.HandleWebconsoleAuditLog)
	router.POST(apiPathAuditRoot+"/generic", audit.HandleGenericAuditLog)

	router.GET(apiPathAuditRoot, audit.SearchAuditLog)
	router.GET(apiPathAuditRoot+"/export", audit.ExportAuditLog)

	b := backend.NewBackend()
	go b.Run()

	err := router.Run(":" + env.Port())
	if err != nil {
		clog.Error("%s", err)
	}
}
