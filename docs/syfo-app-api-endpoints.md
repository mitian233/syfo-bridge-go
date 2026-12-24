# Syfo.app 接口分析

> 调用方式、请求参数与提取出的网络客户端代码见 `syfo-api-client-reference.md` 和 `syfo-api-client-extracted.txt`。

- 目标：`/Applications/Syfo.app`（Flutter macOS AOT，版本 0.2.25 / build 22000120；`syfo.version` 为 v0.4.15）
- 静态来源：`Contents/Frameworks/App.framework/Versions/Current/App`（arm64 + x86_64）字符串与常量
- 动态确认：对 `https://app.syfo.ai` 做无授权的 `OPTIONS/GET` 探测（仅验证路由是否存在及 `Allow` 方法）

## 基础配置与请求特征

| 项 | 值 |
| --- | --- |
| 运行时配置 | `https://app.syfo.ai/syfo-runtime-config.js` → `{"apiBaseUrl":"https://app.syfo.ai","gatewayWsUrl":"wss://gateway.syfo.ai","environment":"prod",...}` |
| 云端 API | `https://app.syfo.ai/api/v1/*`（Go API）；健康检查 `/api/health` |
| 认证 API | `https://app.syfo.ai/api/auth/*`（better-auth；Cookie `better-auth.session_token` / `__Secure-better-auth.session_token`；也支持 `Authorization: Bearer`） |
| 实时通道 | `wss://gateway.syfo.ai`，先 `POST /api/v1/realtime/ws-ticket` 取票据 |
| 桌面客户端请求头 | `X-Syfo-App-Version`、`X-Syfo-App-Build`、`X-Syfo-App-Platform`、`X-Syfo-App-OS`、`X-Syfo-App-Device`、`X-Syfo-App-Install` |
| 其他来源 | `https://media.syfo.ai/`（媒体）、`https://app.syfo.ai/syfo/desktop/mac/update-info?build=`（更新）、`ai.syfo.app://`（OAuth 回跳） |
| 备用/其他域名 | `app-hk.syfo.ai`、`meet.syfo.io`、`cn.syfomeet.gofindbird.cn`、`cname.syfo.cloud`、`sentry.tool.reorc.cloud`（Sentry） |

## 一、云端 API（`/api/v1`，已在生产确认路由与方法）

说明：`{slug}` 为工作区/server slug（探测时用现有 slug `pimax` 验证）；不存在的路由返回 404，存在的路由 `OPTIONS` 返回 `Allow`。`/api/auth/*` 是 better-auth 的 catch-all，`Allow` 中的 GET/POST 只能说明该前缀被框架接管，具体子路径的方法以 better-auth 语义为准。

### 健康检查（1）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/health` |

### 认证（better-auth / SSO）（26）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/auth/change-password` |
| GET, POST | `/api/auth/exchange` |
| GET, POST | `/api/auth/get-session` |
| GET, POST | `/api/auth/google/mobile/handoff` |
| GET, POST | `/api/auth/google/mobile/start` |
| GET, POST | `/api/auth/list-accounts` |
| GET, POST | `/api/auth/list-sessions` |
| GET, POST | `/api/auth/oauth2/consent` |
| GET, POST | `/api/auth/oauth2/continue` |
| GET | `/api/auth/platform/login-options` |
| GET, POST | `/api/auth/poll` |
| GET, POST | `/api/auth/poll/confirm` |
| GET, POST | `/api/auth/request-password-reset` |
| GET, POST | `/api/auth/revoke-session` |
| GET, POST | `/api/auth/revoke-sessions` |
| GET, POST | `/api/auth/send-verification-email` |
| GET, POST | `/api/auth/sign-in/email` |
| GET, POST | `/api/auth/sign-out` |
| GET, POST | `/api/auth/sign-up/email` |
| POST | `/api/auth/sign-up/email/availability` |
| GET, POST | `/api/auth/sso/accounts/set-password` |
| GET, POST | `/api/auth/sso/bindings` |
| GET, POST | `/api/auth/sso/bindings/unlink` |
| GET, POST | `/api/auth/sso/login-options` |
| GET, POST | `/api/auth/sso/mobile/handoff` |
| GET, POST | `/api/auth/update-user` |

### 实时连接（1）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/realtime/ws-ticket` |

### 用户账号（/users/me 等）（16）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/releases` |
| GET, POST | `/api/v1/users/me/agent-config-profiles` |
| GET | `/api/v1/users/me/agent-model-reasoning` |
| GET, PUT | `/api/v1/users/me/app-themes` |
| POST | `/api/v1/users/me/avatar` |
| GET, POST | `/api/v1/users/me/daemon-upgrades` |
| POST | `/api/v1/users/me/desktop-presence` |
| DELETE, PUT | `/api/v1/users/me/meeting-presence` |
| GET, PUT | `/api/v1/users/me/notice-states` |
| GET, PUT | `/api/v1/users/me/notification-preferences` |
| GET, POST | `/api/v1/users/me/notifications` |
| POST | `/api/v1/users/me/open-app-selection` |
| GET, PUT | `/api/v1/users/me/push-settings` |
| GET, PUT | `/api/v1/users/me/self-identity-contacts` |
| GET | `/api/v1/users/me/whats-new` |
| GET | `/api/v1/whats-new` |

### 工作区列表（2）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/servers` |
| GET | `/api/v1/servers/unread-summary` |

### 工作区：Agent / 审批 / 应用 / 附件（20）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/servers/{slug}/agent-models` |
| GET, POST | `/api/v1/servers/{slug}/agents` |
| POST | `/api/v1/servers/{slug}/agents/cloud-requests` |
| POST | `/api/v1/servers/{slug}/agents/create-jobs` |
| GET, POST | `/api/v1/servers/{slug}/agents/disk-pressure` |
| GET | `/api/v1/servers/{slug}/agents/dm-capabilities` |
| GET | `/api/v1/servers/{slug}/agents/hosted-availability` |
| GET | `/api/v1/servers/{slug}/agents/hosted-price` |
| GET | `/api/v1/servers/{slug}/agents/idle-attention` |
| POST | `/api/v1/servers/{slug}/agents/idle-attention/claim` |
| DELETE, GET, PATCH | `/api/v1/servers/{slug}/agents/lifecycle-actions` |
| POST | `/api/v1/servers/{slug}/agents/presence` |
| GET | `/api/v1/servers/{slug}/approvals` |
| GET | `/api/v1/servers/{slug}/approvals/summary` |
| GET, POST | `/api/v1/servers/{slug}/apps` |
| GET, POST | `/api/v1/servers/{slug}/artifacts` |
| POST | `/api/v1/servers/{slug}/artifacts/translation/cards` |
| GET | `/api/v1/servers/{slug}/attachments` |
| POST | `/api/v1/servers/{slug}/attachments/server` |
| POST | `/api/v1/servers/{slug}/attachments/upload-url` |

### 工作区：成员 / 频道 / 私信 / 收件箱（13）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/servers/{slug}/channel-join-requests` |
| GET, POST | `/api/v1/servers/{slug}/channels` |
| POST | `/api/v1/servers/{slug}/dms` |
| GET, POST | `/api/v1/servers/{slug}/inbox` |
| POST | `/api/v1/servers/{slug}/invite-requests` |
| GET, POST | `/api/v1/servers/{slug}/invites` |
| POST | `/api/v1/servers/{slug}/meeting-presence` |
| GET | `/api/v1/servers/{slug}/members` |
| DELETE, PATCH | `/api/v1/servers/{slug}/members/me` |
| GET | `/api/v1/servers/{slug}/needs-me` |
| GET, POST | `/api/v1/servers/{slug}/reminders` |
| GET, POST | `/api/v1/servers/{slug}/saved-messages` |
| GET | `/api/v1/servers/{slug}/threads/followed` |

### 工作区：任务（4）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/servers/{slug}/tasks` |
| GET | `/api/v1/servers/{slug}/tasks/anchors` |
| GET | `/api/v1/servers/{slug}/tasks/assignees` |
| GET | `/api/v1/servers/{slug}/tasks/counts` |

### 工作区：计费与订阅（13）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/servers/{slug}/billing/cloud-checkout` |
| POST | `/api/v1/servers/{slug}/billing/cloud-checkout/reconcile` |
| GET, PATCH | `/api/v1/servers/{slug}/billing/cloud-subscription` |
| POST | `/api/v1/servers/{slug}/billing/cloud-subscription/cancel` |
| POST | `/api/v1/servers/{slug}/billing/cloud-subscription/portal` |
| POST | `/api/v1/servers/{slug}/billing/cloud-subscription/resume` |
| POST | `/api/v1/servers/{slug}/billing/cloud-subscription/switch-preview` |
| GET | `/api/v1/servers/{slug}/billing/credit-usage` |
| GET | `/api/v1/servers/{slug}/billing/extra-credits` |
| GET, PUT | `/api/v1/servers/{slug}/billing/notification-recipients` |
| GET, PUT | `/api/v1/servers/{slug}/billing/profile` |
| POST | `/api/v1/servers/{slug}/billing/profile/retry` |
| GET, POST | `/api/v1/servers/{slug}/billing/runway-alert` |

### 工作区：联系人与邀请（6）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/servers/{slug}/collaboration-contact-link` |
| GET, POST | `/api/v1/servers/{slug}/collaboration-contacts` |
| GET, POST | `/api/v1/servers/{slug}/collaboration-contacts/self-identities` |
| GET | `/api/v1/servers/{slug}/credit-invitation-binding` |
| POST | `/api/v1/servers/{slug}/credit-invitation-redemptions` |
| GET, POST | `/api/v1/servers/{slug}/registration-credit-invitation` |

### 工作区：知识库（1）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/servers/{slug}/kbs` |

### 工作区：Vault（2）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/servers/{slug}/vault/provisionable-secrets` |
| GET, POST | `/api/v1/servers/{slug}/vault/secrets` |

### 工作区：机器 / MCP / 插件（6）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/servers/{slug}/machines` |
| GET, POST | `/api/v1/servers/{slug}/mcp-connections` |
| GET | `/api/v1/servers/{slug}/plugin-connection-types` |
| GET, POST | `/api/v1/servers/{slug}/plugin-connections` |
| POST | `/api/v1/servers/{slug}/plugin-connections/app-registrations` |
| POST | `/api/v1/servers/{slug}/plugin-connections/verify` |

### 工作区：应用市场（1）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/servers/{slug}/marketplace/catalog` |

### 工作区：设置 / 用量 / 搜索（12）

| 方法 | 路径 |
| --- | --- |
| GET | `/api/v1/servers/{slug}/deletion-protection` |
| GET, PATCH | `/api/v1/servers/{slug}/profile` |
| DELETE, POST | `/api/v1/servers/{slug}/profile/avatar` |
| GET, PUT | `/api/v1/servers/{slug}/push/mute` |
| GET | `/api/v1/servers/{slug}/search` |
| GET, PATCH | `/api/v1/servers/{slug}/sidebar-preferences` |
| GET, POST | `/api/v1/servers/{slug}/sso-config` |
| POST | `/api/v1/servers/{slug}/translations` |
| GET | `/api/v1/servers/{slug}/usage/agents` |
| GET | `/api/v1/servers/{slug}/usage/frame` |
| GET | `/api/v1/servers/{slug}/usage/members` |
| GET | `/api/v1/servers/{slug}/usage/websites` |

### 其他云 API（邀请、主题、产品等）（2）

| 方法 | 路径 |
| --- | --- |
| POST | `/api/v1/app-themes/shares` |
| GET | `/api/v1/hosted-app-auth/access/authorize` |

### 频道线程（1）

| 方法 | 路径 |
| --- | --- |
| DELETE, POST | `/api/channels/threads/done` |

### 管理后台（admin）（78）

| 方法 | 路径 |
| --- | --- |
| GET, POST | `/api/v1/admin/agent-models` |
| GET | `/api/v1/admin/agents` |
| GET, POST | `/api/v1/admin/android-releases` |
| POST | `/api/v1/admin/android-releases/current` |
| GET | `/api/v1/admin/app-data/devices` |
| GET | `/api/v1/admin/app-data/issues` |
| GET | `/api/v1/admin/app-data/perf` |
| GET | `/api/v1/admin/app-data/summary` |
| GET | `/api/v1/admin/audit` |
| GET, POST | `/api/v1/admin/client-products` |
| GET | `/api/v1/admin/cloud-desktop-billing/charges` |
| GET | `/api/v1/admin/computers` |
| GET | `/api/v1/admin/config` |
| POST | `/api/v1/admin/config/clouddesk/verify` |
| DELETE, PUT | `/api/v1/admin/config/groups/clouddesk-pricing` |
| GET, POST | `/api/v1/admin/credit-invitation-codes` |
| GET | `/api/v1/admin/daemon-upgrades` |
| GET | `/api/v1/admin/daemon-upgrades/stats` |
| GET, POST | `/api/v1/admin/desktop-releases` |
| POST | `/api/v1/admin/desktop-releases/current` |
| PUT | `/api/v1/admin/desktop-releases/minimum-build` |
| PUT | `/api/v1/admin/desktop-releases/notes` |
| GET | `/api/v1/admin/desktop-releases/update-info` |
| POST | `/api/v1/admin/desktop-releases/upload-url` |
| GET, PATCH | `/api/v1/admin/disaster-backup` |
| GET | `/api/v1/admin/features` |
| GET, PATCH | `/api/v1/admin/hosted-agents` |
| GET, POST | `/api/v1/admin/hosted-agents/cloud-hosts` |
| GET | `/api/v1/admin/hosted-agents/config` |
| GET | `/api/v1/admin/hosted-agents/disk-pressure` |
| POST | `/api/v1/admin/hosted-agents/disk-pressure/expand` |
| POST | `/api/v1/admin/hosted-agents/hosts/test` |
| GET | `/api/v1/admin/hosted-agents/overview` |
| POST | `/api/v1/admin/hosted-agents/profiles` |
| GET | `/api/v1/admin/hosted-agents/usage` |
| GET, PATCH | `/api/v1/admin/hosted-app-billing` |
| GET, POST | `/api/v1/admin/hosted-app-fc-certificates` |
| GET, POST | `/api/v1/admin/hosted-app-tidb-pool` |
| GET, PUT | `/api/v1/admin/ios-release/current` |
| GET, PATCH | `/api/v1/admin/model-gateway` |
| GET, POST | `/api/v1/admin/operators` |
| GET, PATCH, POST | `/api/v1/admin/ops-alerts` |
| POST | `/api/v1/admin/ops-alerts/test` |
| GET | `/api/v1/admin/overview` |
| GET | `/api/v1/admin/overview-metrics` |
| GET | `/api/v1/admin/overview-metrics/credit-frame` |
| GET | `/api/v1/admin/overview-metrics/credit-live` |
| GET | `/api/v1/admin/overview-metrics/credit-summary` |
| GET | `/api/v1/admin/overview-metrics/dau` |
| GET | `/api/v1/admin/overview-metrics/new-orgs` |
| GET | `/api/v1/admin/overview-metrics/new-users` |
| GET | `/api/v1/admin/overview-metrics/org-options` |
| GET | `/api/v1/admin/overview-metrics/org-shape` |
| GET | `/api/v1/admin/overview-metrics/orgs` |
| GET | `/api/v1/admin/overview-metrics/orgs/frame` |
| GET | `/api/v1/admin/overview-metrics/payments` |
| GET | `/api/v1/admin/plugin-releases/published` |
| POST | `/api/v1/admin/plugin-releases/resolve` |
| POST | `/api/v1/admin/plugin-releases/submit` |
| GET | `/api/v1/admin/powerpack-upgrades` |
| GET | `/api/v1/admin/powerpack-upgrades/stats` |
| GET | `/api/v1/admin/powerpack/machines` |
| GET, POST | `/api/v1/admin/powerpack/retail-prices` |
| PUT | `/api/v1/admin/powerpack/retail-prices/batch` |
| GET | `/api/v1/admin/powerpack/retail-prices/export` |
| POST | `/api/v1/admin/powerpack/retail-prices/import` |
| GET | `/api/v1/admin/powerpack/settlements` |
| GET, POST | `/api/v1/admin/release-notes` |
| GET | `/api/v1/admin/servers` |
| GET | `/api/v1/admin/servers/options` |
| GET | `/api/v1/admin/session` |
| GET | `/api/v1/admin/usage-cost-detail` |
| GET | `/api/v1/admin/users` |
| GET, POST | `/api/v1/admin/whats-new-cards` |
| POST | `/api/v1/admin/whats-new-cards/images` |
| POST | `/api/v1/admin/whats-new-cards/media` |
| POST | `/api/v1/admin/whats-new-cards/media/upload-url` |
| POST | `/api/v1/admin/whats-new-cards/translate` |

## 二、Web / Syfo Server API（`/api/*`，二进制中存在，但 `app.syfo.ai` 上多为 404）

这些路径出现在客户端字符串中，但当前 `app.syfo.ai` 上除 `/api/auth/*`、`/api/health`、`/api/channels/threads/done` 外基本返回 Next 404。它们更像是连接自建 / Syfo Server 实例（`serverUrl`）时使用的 `/api/*` 接口，或者是旧版接口。方法无法从 OPTIONS 得到。

### 个人资料

- `/api/me`
- `/api/me/avatar`
- `/api/me/bind-old`
- `/api/me/name`
- `/api/meetings`

### 会议 / 日历

- `/api/calendars`
- `/api/calendars/google/start`
- `/api/guest/meetings`

### 其他

- `/api/client-log`
- `/api/geo/places`
- `/api/open`
- `/api/settings`

### 内容 / 素材 / 其他

- `/api/scribes`
- `/api/trash`

### 套餐 / 条款 / Syfo Connect

- `/api/plans`
- `/api/plans/now`
- `/api/syfo`
- `/api/syfo/connect`
- `/api/terms`
- `/api/terms/ask`
- `/api/terms/delete`
- `/api/terms/detail`
- `/api/terms/facts`
- `/api/terms/merge`
- `/api/terms/request`

### 聊天 / 频道 / 通话

- `/api/chat/files`

### 联系人 / 人脉

- `/api/contact-notes`
- `/api/persons`
- `/api/persons/merge`
- `/api/relations`
- `/api/relations/ask`
- `/api/relations/pair`

### 问答 / 搜索 / 术语

- `/api/asks`
- `/api/asks/every`
- `/api/glossary`
- `/api/search`

### 带 ID 前缀（路径以 `/` 结尾，需拼接参数）

- `/api/auth/sso/{id}`
- `/api/calendars/{id}`
- `/api/call/{id}`
- `/api/clips/{id}`
- `/api/contact-notes/{id}`
- `/api/contacts/{id}`
- `/api/guest/meetings/{id}`
- `/api/hooks/{id}`
- `/api/invites/{id}`
- `/api/j/{id}`
- `/api/live/g/{id}`
- `/api/materials/{id}`
- `/api/meetings/{id}`
- `/api/persons/{id}`
- `/api/plans/{id}`
- `/api/scribes/{id}`
- `/api/syfo/grants/{id}`
- `/api/terms/facts/{id}`
- `/api/todos/{id}`
- `/api/trash/{id}`
- `/api/v1/app-themes/shares/{id}`
- `/api/v1/client-products/{id}`
- `/api/v1/contact-links/{id}`
- `/api/v1/credit-invitation-codes/{id}`
- `/api/v1/devices/setup/{id}`
- `/api/v1/internal/attachments/download/{id}`
- `/api/v1/internal/attachments/office-preview/{id}`
- `/api/v1/invites/{id}`
- `/api/v1/onboarding/invites/{id}`
- `/api/v1/servers/{id}`
- `/api/v1/users/me/contact-requests/{id}`
- `/api/v1/users/me/notifications/{id}`
- `/api/v1/users/me/notifications/invites/{id}`
- `/api/view/{id}`

## 三、工作区动态路由片段（拼接在 `/api/v1/servers/{slug}` 或资源 ID 之后）

下面这些片段单独出现在字符串池中，不是完整路径。已在 `pimax` 工作区确认可作为 `/api/v1/servers/{slug}<片段>` 访问的会标注 ✅；其余需要拼在具体资源 ID 下（例如 `/threads/{id}/followers`、`/tasks/{id}/...`）。

- `/access/selected-users`
- `/agents/cloud-requests` ✅
- `/agents/create-jobs` ✅
- `/agents/disk-pressure` ✅
- `/agents/dm-capabilities` ✅
- `/agents/hosted-availability` ✅
- `/agents/hosted-price` ✅
- `/agents/idle-attention` ✅
- `/agents/idle-attention/claim` ✅
- `/agents/lifecycle-actions` ✅
- `/agents/presence` ✅
- `/app-data/devices`
- `/app-data/issues`
- `/approvals/summary` ✅
- `/artifacts/translation/cards` ✅
- `/attachments/server` ✅
- `/attachments/upload-url` ✅
- `/avatars/agent-presets`
- `/billing/action-eligibility`
- `/billing/cloud-checkout` ✅
- `/billing/cloud-checkout/reconcile` ✅
- `/billing/cloud-subscription` ✅
- `/billing/cloud-subscription/cancel` ✅
- `/billing/cloud-subscription/portal` ✅
- `/billing/cloud-subscription/resume` ✅
- `/billing/cloud-subscription/switch-preview` ✅
- `/billing/credit-usage` ✅
- `/billing/extra-credits` ✅
- `/billing/notification-recipients` ✅
- `/billing/profile` ✅
- `/billing/profile/retry` ✅
- `/billing/runway-alert` ✅
- `/call/invite`
- `/call/release`
- `/cloud-subscription/cancel`
- `/cloud-subscription/resume`
- `/collaboration-contacts/self-identities` ✅
- `/config/groups`
- `/corrections/ask`
- `/credit-adjustments/preview`
- `/daemon-update/check`
- `/daemon-update/upgrade`
- `/domains/default`
- `/history-clear/undo`
- `/hosted-app-billing/apps`
- `/join-code/regenerate`
- `/plugin-connections/app-registrations` ✅
- `/plugin-connections/verify` ✅
- `/powerpack/requests`
- `/profile/avatar` ✅
- `/push/mute` ✅
- `/relations/ask`
- `/ring/cancel`
- `/share/thread`
- `/tasks/anchors` ✅
- `/tasks/assignees` ✅
- `/tasks/counts` ✅
- `/thread/followers`
- `/thread/share`
- `/threads/followed` ✅
- `/usage/agents` ✅
- `/usage/frame` ✅
- `/usage/members` ✅
- `/usage/websites` ✅
- `/vault/credential-requests`
- `/vault/provisionable-secrets` ✅
- `/vault/secrets` ✅
- `/wiki/request`
- `/wiki/requests`
- `/ws/ingest`
- `/ws/live/g`
- `/ws/watch`

## 四、Web 页面 / 深链 / 其他路由

- `ai.syfo.app:// (OAuth 回调)`
- `/oauth/consent`
- `/oauth2/authorize`
- `/call/invite`
- `/join/`
- `/invite/{code}`
- `/share/thread/`
- `/j/{code}`
- `/live`
- `/syfo/android/download`
- `/syfo/desktop/{platform}/...`
- `/app/v2/`

## 五、外部模型 Provider 地址（用户可配置的网关/模型地址，不是 Syfo 自身 API）

- `https://api.openai.com/v1`
- `https://api.anthropic.com`
- `https://api.deepseek.com/anthropic`
- `https://open.bigmodel.cn/api/anthropic`
- `https://ark.cn-beijing.volces.com/api/coding`
- `https://dashscope.aliyuncs.com/apps/anthropic`
- `https://api.kimi.com/coding/`
- `https://api.minimax.cn/anthropic`
- `https://token-plan-cn.xiaomimimo.com/anthropic`
