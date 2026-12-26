# kubecube-audit

kubecube-audit 为 KubeCube 提供审计服务，对 KubeCube 和 K8s 产生的审计日志进行记录和管理。

## 解决什么问题

它可以帮助集群管理员处理以下问题：

- 发生了什么？
- 什么时候发生的？
- 谁触发的？
- 活动发生在哪个（些）对象上？
- 在哪观察到的？
- 它从哪触发的？
- 活动的后续处理行为是什么？

## 使用说明

`make` 在本地构建 `bin/audit`。直连默认端口 8888，先访问 `GET /healthz`。
服务前缀为 `/api/v1/cube/audit`，经前端网关时用 `/api/v1/audit`。
在前缀后加 `/enabled` 查询开关，加 `/status` 分别检查采集、目标可达和索引查询探针。
外部目标须同时设置 AUDIT_WEBHOOK_HOST、AUDIT_WEBHOOK_INDEX 和 AUDIT_WEBHOOK_TYPE，
三者全空时使用内置 Elasticsearch。

向前缀下的 `/k8s`、`/cube`、`/generic` 或 `/webconsole` 提交事件。
200 表示已入队，持久化仍在等待。400 需更正格式，503 时检查状态或减小批次。
管理员在前缀后加 `?page=1&size=10` 查询第一页，终端会话可按 `terminalSession` 筛选。
导出前以相同条件访问 `/export?preview=true` 核对命中数和可导出数。下载响应中的
X-Audit-Total、X-Audit-Exported、X-Audit-Truncated 分别表示总数、实际行数及是否截断。
超过一万条时缩小时间范围，空结果只包含表头。

- kubecube-audit 服务在用户一键部署时也会同时部署，接收来自 KubeCube 和 Kubernetes 的审计日志。

- 该服务会将接收到的日志发送到配置的 Elasticsearch 地址（如果用户未配置 Elasticsearch 地址，发送到内部 Elasticsearch）。

- 审计功能默认开启，如果希望关闭审计功能，参考[操作审计使用文档](https://www.kubecube.io/docs/user-guide/administration/audit/)

### 审计查询和导出

![审计界面](./docs/审计界面.png)

#### 查询

提供审计查询功能，用户可以在页面查询产生的审计日志，由 kubecube-audit 对 Elasticsearch 中的日志进行查询。

查询功能仅限平台管理员，对其他角色用户不开放入口。

#### 导出

支持对查询到的审计结果进行导出，权限限制同上。

用户首先进行查询日志，选择导出时，默认根据刚刚查询的过滤参数重新查询，查询条数不大于为10000条。文件格式默认为 csv 格式。

## 验证终端审计

在本机回环端口启动独立的临时 Elasticsearch 7，并将 `kubecube-webconsole` 检出至本仓库的同级目录。
从审计仓库运行下列命令。端口应与临时实例一致。

```sh
TERMINAL_TEST_ES=http://127.0.0.1:19478 go test -mod=vendor -count=1 -v -run '^TestTerminalRoundTrip

```
MITC License

Copyright (c) 2021 KubeCube Authors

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
```
 ./pkg/audit
```

测试用真实终端上报客户端向独立索引写入一条合成命令，按会话查回账号、Pod、时间和输入，
并确认关闭输出采集时没有发送输出正文。测试默认跳过，无需访问集群。核验后请清理临时实例。

## 开源协议

```
MITC License

Copyright (c) 2021 KubeCube Authors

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
```
