# Syfo.app 网络客户端与参数说明

本文件基于两类来源整理：

1. `app.syfo.ai` 网页端实际加载的 Next.js/Turbopack JS 客户端模块（已提取为同目录下 `syfo-api-client-extracted.txt`）。这些模块就是网页端发请求用的 `xxxApi` 对象，包含函数名、URL 模板、HTTP 方法、query 参数和请求体写法。
2. 桌面端 Flutter AOT 二进制中的接口路径常量与模型类名（见 `syfo-app-api-endpoints.md`）。

网页端和桌面端共用同一套云端 API（`/api/v1/*`），因此网页端客户端代码可以直接作为桌面端接口调用说明；桌面端独有的后台管理接口没有出现在网页端公开 chunk 中。

## 一、怎么调用

### 基础地址

- 生产环境：`https://app.syfo.ai`（来自 `GET /syfo-runtime-config.js` 的 `apiBaseUrl`）
- 实时 WebSocket：`wss://gateway.syfo.ai`（`POST /api/v1/realtime/ws-ticket` 取票据后连接）
- 工作区接口统一带工作区 slug：`/api/v1/servers/{serverSlug}/...`，例如 `pimax`

### 身份

桌面端和网页端都用浏览器会话 Cookie 调 API：

1. `POST /api/auth/sign-in/email`，JSON body：`{"email":"...","password":"..."}`
2. 响应通过 `Set-Cookie` 写入 `better-auth.session_token`（HTTPS 下为 `__Secure-better-auth.session_token`）
3. 之后每个请求带 `Cookie: better-auth.session_token=...`（网页端代码用 `fetch(..., {credentials:"include"})` 自动完成）

桌面端还会附加以下请求头：`X-Syfo-App-Version`、`X-Syfo-App-Build`、`X-Syfo-App-Platform`、`X-Syfo-App-OS`、`X-Syfo-App-Device`、`X-Syfo-App-Install`。普通 JSON 请求头为 `Content-Type: application/json`。

### curl 示例

```bash
# 登录并保存 Cookie
curl -i -c cookies.txt https://app.syfo.ai/api/auth/sign-in/email \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"your-password"}'

# 列出工作区 pimax 的任务（参数见 tasksApi.list）
curl -b cookies.txt 'https://app.syfo.ai/api/v1/servers/pimax/tasks?format=columnar&channelId=CHANNEL_ID&status=todo&limit=50'

# 把任务指派给某人
curl -b cookies.txt -X PUT https://app.syfo.ai/api/v1/servers/pimax/tasks/TASK_ID/assignee \
  -H 'Content-Type: application/json' -d '{"assignee":"USER_OR_AGENT_PRINCIPAL_ID"}'

# 改任务状态
curl -b cookies.txt -X PATCH https://app.syfo.ai/api/v1/servers/pimax/tasks/TASK_ID/status \
  -H 'Content-Type: application/json' -d '{"status":"in_progress"}'

# 修改服务器昵称
curl -b cookies.txt -X PATCH https://app.syfo.ai/api/v1/servers/pimax/profile \
  -H 'Content-Type: application/json' -d '{"displayName":"新昵称"}'
```

状态值范围来自客户端常量：`TASK_STATUS_ORDER = ["todo","in_progress","in_review","done","closed"]`（另有用例中的 `blocked`，由阻塞关系推导）。

### 错误格式

非 2xx 时客户端读取响应 JSON 的 `error` / `message` / `code` 字段；未登录通常返回 `401 {"error":"unauthorized"}`，路由不存在返回 404。

## 二、核心 API 模块参数表

说明：

- `路径` 中的 `{serverSlug}` 是工作区 slug；其他花括号为路径参数。
- `Query` 列是该函数会放进 URL 查询串的字段名。
- `Body` 为客户端直接写出的 JSON 字段；`JSON body（参数 x）` 表示客户端直接把调用方传入的对象序列化，字段取决于调用方/服务端模型。完整请求逻辑见 `syfo-api-client-extracted.txt` 对应模块。

### adminApi

来源 chunk：`0-s5pm-vbo37t.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `addOperator()` | POST | `/api/v1/admin/operators` | — | JSON 对象（调用方传入） |
| `batchUpdatePowerpackRetailPrices()` | PUT | `/api/v1/admin/powerpack/retail-prices/batch` | — | JSON 对象（调用方传入） |
| `commitPlatformActionCard()` | POST | `/api/v1/admin/action-cards/{param1}/commit` | — | {attempt, ...} |
| `completeClientProductPackageUpload()` | POST | `/api/v1/admin/client-products/{param1}/packages/{param2}` | — | JSON 对象（调用方传入） |
| `completeDesktopReleaseUpload()` | POST | `/api/v1/admin/desktop-releases` | — | {platform, ...} |
| `copyWhatsNewCardImageFromShare()` | POST | `/api/v1/admin/whats-new-cards/images` | — | {shareUrl} |
| `copyWhatsNewCardMediaFromShare()` | POST | `/api/v1/admin/whats-new-cards/media` | — | {shareUrl} |
| `createAgentModel()` | POST | `/api/v1/admin/agent-models` | — | JSON 对象（调用方传入） |
| `createClientProduct()` | POST | `/api/v1/admin/client-products` | — | JSON 对象（调用方传入） |
| `createCreditInvitationCode()` | POST | `/api/v1/admin/credit-invitation-codes` | — | JSON 对象（调用方传入） |
| `createHostedAgentProfile()` | POST | `/api/v1/admin/hosted-agents/profiles` | — | JSON 对象（调用方传入） |
| `createHostedCloudHost()` | POST | `/api/v1/admin/hosted-agents/cloud-hosts` | — | JSON 对象（调用方传入） |
| `createOperatorRole()` | POST | `/api/v1/admin/operator-roles` | — | JSON 对象（调用方传入） |
| `createPowerpackRetailPrice()` | POST | `/api/v1/admin/powerpack/retail-prices` | — | JSON 对象（调用方传入） |
| `createReleaseNoteDraft()` | POST | `/api/v1/admin/release-notes` | — | {version} |
| `createServerTokenswitchApiKey()` | POST | `/api/v1/admin/servers/{serverSlug}/tokenswitch-api-keys` | — | JSON 对象（调用方传入） |
| `createWhatsNewCard()` | POST | `/api/v1/admin/whats-new-cards` | — | JSON 对象（调用方传入） |
| `declinePlatformActionCard()` | POST | `/api/v1/admin/action-cards/{param1}/decline` | — | {} |
| `deleteAgentModel()` | DELETE | `/api/v1/admin/agent-models/{param1}` | — | — |
| `deleteHostedAgentInstance()` | DELETE | `/api/v1/admin/hosted-agents/instances/{param1}` | — | — |
| `deleteHostedAgentInstanceFast()` | DELETE | `/api/v1/admin/hosted-agents/instances/{param1}` | refresh=0 | — |
| `deleteHostedAgentProfile()` | DELETE | `/api/v1/admin/hosted-agents/profiles/{param1}` | — | — |
| `deleteHostedAgentProfileFast()` | DELETE | `/api/v1/admin/hosted-agents/profiles/{param1}` | refresh=0 | — |
| `deleteOperatorRole()` | DELETE | `/api/v1/admin/operator-roles/{param1}` | — | — |
| `deletePowerpackRetailPrice()` | DELETE | `/api/v1/admin/powerpack/retail-prices/{param1}` | — | {reason} |
| `disableCreditInvitationCode()` | POST | `/api/v1/admin/credit-invitation-codes/{code}/disable` | — | {reason} |
| `endWhatsNewCard()` | POST | `/api/v1/admin/whats-new-cards/{param1}/end` | — | — |
| `evaluateOpsAlerts()` | POST | `/api/v1/admin/ops-alerts` | — | — |
| `exportPowerpackRetailPrices()` | GET | `/api/v1/admin/powerpack/retail-prices/export` | — | — |
| `finishWhatsNewCardMediaUpload()` | POST | `/api/v1/admin/whats-new-cards/media` | — | {uploadKey} |
| `getAgent()` | GET | `/api/v1/admin/agents/{agentId}` | — | — |
| `getAppDataDevice()` | GET | `/api/v1/admin/app-data/devices/{deviceId}` | — | — |
| `getAppDataIssue()` | GET | `/api/v1/admin/app-data/issues/{param1}` | — | — |
| `getAppDataSummary()` | GET | `/api/v1/admin/app-data/summary` | — | — |
| `getComputer()` | GET | `/api/v1/admin/computers/{param1}` | — | — |
| `getComputerAgentBusyStatus()` | GET | `/api/v1/admin/computers/{param1}/agent-busy-status` | — | — |
| `getComputerDaemonUpgrades()` | GET | `/api/v1/admin/computers/{param1}/daemon-upgrades` | — | — |
| `getDaemonUpgrades()` | GET | `/api/v1/admin/daemon-upgrades` | — | — |
| `getDaemonUpgradesStats()` | GET | `/api/v1/admin/daemon-upgrades/stats` | — | — |
| `getDesktopUpdateInfo()` | GET | `/api/v1/admin/desktop-releases/update-info` | platform={param1} | — |
| `getDisasterBackup()` | GET | `/api/v1/admin/disaster-backup` | — | — |
| `getHostedAgentObservability()` | GET | `/api/v1/admin/hosted-agents/usage` | — | — |
| `getHostedAgents()` | GET | `/api/v1/admin/hosted-agents` | — | — |
| `getHostedAgentsConfig()` | GET | `/api/v1/admin/hosted-agents/config` | — | — |
| `getHostedAgentsOverview()` | GET | `/api/v1/admin/hosted-agents/overview` | — | — |
| `getHostedAppBilling()` | GET | `/api/v1/admin/hosted-app-billing` | — | — |
| `getHostedAppBillingDetail()` | GET | `/api/v1/admin/hosted-app-billing/apps/{appId}` | — | — |
| `getHostedAppFcCertificates()` | GET | `/api/v1/admin/hosted-app-fc-certificates` | — | — |
| `getHostedAppOperationDebug()` | GET | `/api/v1/admin/hosted-app-operations/{param1}/debug` | — | — |
| `getHostedAppTiDBPool()` | GET | `/api/v1/admin/hosted-app-tidb-pool` | — | — |
| `getHostedHostPfx()` | GET | `/api/v1/admin/hosted-agents/hosts/{param1}/pfx` | — | — |
| `getModelGateway()` | GET | `/api/v1/admin/model-gateway` | — | — |
| `getOpsAlerts()` | GET | `/api/v1/admin/ops-alerts` | — | — |
| `getOverview()` | GET | `/api/v1/admin/overview` | — | — |
| `getPlatformActionCard()` | GET | `/api/v1/admin/action-cards/{param1}` | — | — |
| `getPluginReleasesPublished()` | GET | `/api/v1/admin/plugin-releases/published` | — | — |
| `getPowerpackRetailPrices()` | GET | `/api/v1/admin/powerpack/retail-prices` | — | — |
| `getPowerpackUpgrades()` | GET | `/api/v1/admin/powerpack-upgrades` | — | — |
| `getPowerpackUpgradesStats()` | GET | `/api/v1/admin/powerpack-upgrades/stats` | — | — |
| `getReleaseNote()` | GET | `/api/v1/admin/release-notes/{param1}` | — | — |
| `getServer()` | GET | `/api/v1/admin/servers/{serverSlug}` | — | — |
| `getServerAgentTokenswitchApiKey()` | GET | `/api/v1/admin/servers/{serverSlug}/agents/{agentId}/tokenswitch-api-key` | — | — |
| `getServerFeatures()` | GET | `/api/v1/admin/servers/{serverSlug}/features` | — | — |
| `getServerKbStorageLimit()` | GET | `/api/v1/admin/servers/{serverSlug}/kb-storage-limit` | — | — |
| `getServerOptions()` | GET | `/api/v1/admin/servers/options` | — | — |
| `getServerRealtimeCreditConsumption()` | GET | `/api/v1/admin/servers/{serverSlug}/billing/credit-usage/realtime` | — | — |
| `getServerSsoEntitlement()` | GET | `/api/v1/admin/servers/{serverSlug}/sso-entitlement` | — | — |
| `getServerUsageAgents()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/agents` | — | — |
| `getServerUsageFrame()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/frame` | — | — |
| `getServerUsageMembers()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/members` | — | — |
| `getServerUsageModels()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/models` | — | — |
| `getServerUsageSeries()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/series` | — | — |
| `getServerUsageSummary()` | GET | `/api/v1/admin/servers/{serverSlug}/usage/summary` | — | — |
| `getServerWithEnterpriseMetrics()` | GET | `/api/v1/admin/servers/{serverSlug}` | includeEnterpriseMetrics=true | — |
| `getSession()` | GET | `/api/v1/admin/session` | — | — |
| `getSuperBridgeBilling()` | GET | `/api/v1/admin/super-bridge/billing` | — | — |
| `getUser()` | GET | `/api/v1/admin/users/{userId}` | — | — |
| `importPowerpackRetailPrices()` | POST | `/api/v1/admin/powerpack/retail-prices/import` | — | JSON 对象（调用方传入） |
| `listAgentModels()` | GET | `/api/v1/admin/agent-models` | — | — |
| `listAgents()` | GET | `/api/v1/admin/agents` | — | — |
| `listAndroidReleases()` | GET | `/api/v1/admin/android-releases` | — | — |
| `listAppDataDevices()` | GET | `/api/v1/admin/app-data/devices` | — | — |
| `listAppDataIssues()` | GET | `/api/v1/admin/app-data/issues` | — | — |
| `listAudit()` | GET | `/api/v1/admin/audit` | — | — |
| `listClientProducts()` | GET | `/api/v1/admin/client-products` | — | — |
| `listComputers()` | GET | `/api/v1/admin/computers` | — | — |
| `listConfig()` | GET | `/api/v1/admin/config` | — | — |
| `listCreditInvitationBindings()` | GET | `/api/v1/admin/credit-invitation-codes/{code}/bindings` | — | — |
| `listCreditInvitationCodes()` | GET | `/api/v1/admin/credit-invitation-codes` | — | — |
| `listCreditInvitationRedemptions()` | GET | `/api/v1/admin/credit-invitation-codes/{code}/redemptions` | — | — |
| `listDesktopReleases()` | GET | `/api/v1/admin/desktop-releases` | platform={param1} | — |
| `listFeatureFlags()` | GET | `/api/v1/admin/features` | — | — |
| `listHostedCloudHosts()` | GET | `/api/v1/admin/hosted-agents/cloud-hosts` | — | — |
| `listLighthouseBlueprints()` | GET | `/api/v1/admin/hosted-agents/cloud-hosts` | resource=blueprints | — |
| `listLighthouseOptions()` | GET | `/api/v1/admin/hosted-agents/cloud-hosts` | — | — |
| `listOperatorRoles()` | GET | `/api/v1/admin/operator-roles` | — | — |
| `listOperators()` | GET | `/api/v1/admin/operators` | — | — |
| `listPowerpackMachines()` | GET | `/api/v1/admin/powerpack/machines` | — | — |
| `listPowerpackSettlements()` | GET | `/api/v1/admin/powerpack/settlements` | — | — |
| `listReleaseNotes()` | GET | `/api/v1/admin/release-notes` | — | — |
| `listServerMembers()` | GET | `/api/v1/admin/servers/{serverSlug}/members` | — | — |
| `listServerTokenswitchApiKeys()` | GET | `/api/v1/admin/servers/{serverSlug}/tokenswitch-api-keys` | — | — |
| `listServers()` | GET | `/api/v1/admin/servers` | — | — |
| `listUsers()` | GET | `/api/v1/admin/users` | — | — |
| `listWhatsNewCards()` | GET | `/api/v1/admin/whats-new-cards` | — | — |
| `mutateComputerPowerpack()` | POST | `/api/v1/admin/computers/{param1}/powerpack/{param2}` | — | — |
| `publishReleaseNote()` | POST | `/api/v1/admin/release-notes/{param1}/publish` | — | JSON 对象（调用方传入） |
| `refreshHostedAppTiDBPool()` | POST | `/api/v1/admin/hosted-app-tidb-pool` | — | {action} |
| `requestClientProductPackageUpload()` | POST | `/api/v1/admin/client-products/{param1}/packages/{param2}/upload-url` | — | JSON 对象（调用方传入） |
| `requestDesktopReleaseUpload()` | POST | `/api/v1/admin/desktop-releases/upload-url` | — | {platform, sizeBytes, sha256, appcastItem} |
| `requestWhatsNewCardMediaUpload()` | POST | `/api/v1/admin/whats-new-cards/media/upload-url` | — | JSON 对象（调用方传入） |
| `resetConfig()` | DELETE | `/api/v1/admin/config/{param1}` | — | — |
| `resetConfigGroup()` | DELETE | `/api/v1/admin/config/groups/{param1}` | — | — |
| `resolvePluginRelease()` | POST | `/api/v1/admin/plugin-releases/resolve` | — | JSON 对象（调用方传入） |
| `revealServerAgentTokenswitchApiKey()` | POST | `/api/v1/admin/servers/{serverSlug}/agents/{agentId}/tokenswitch-api-key` | — | — |
| `revealServerTokenswitchApiKey()` | POST | `/api/v1/admin/servers/{serverSlug}/tokenswitch-api-keys//key` | — | — |
| `saveClientProductRelease()` | PUT | `/api/v1/admin/client-products/{param1}/releases/{releaseId}` | — | {release} |
| `saveDesktopReleaseNotes()` | PUT | `/api/v1/admin/desktop-releases/notes` | — | JSON 对象（调用方传入） |
| `saveHostedAgentConfig()` | PATCH | `/api/v1/admin/hosted-agents` | refresh=0 | JSON 对象（调用方传入） |
| `saveHostedAgentProfile()` | POST | `/api/v1/admin/hosted-agents/profiles` | refresh=0 | JSON 对象（调用方传入） |
| `saveHostedAgentProfileUpdate()` | PUT | `/api/v1/admin/hosted-agents/profiles/{param1}` | refresh=0 | JSON 对象（调用方传入） |
| `saveReleaseNoteTranslation()` | PUT | `/api/v1/admin/release-notes/{param1}` | — | JSON 对象（调用方传入） |
| `selectHostedAppTiDBProject()` | POST | `/api/v1/admin/hosted-app-tidb-pool` | — | {action, projectId} |
| `setCurrentAndroidRelease()` | POST | `/api/v1/admin/android-releases/current` | — | {..., confirmSetCurrent} |
| `setCurrentDesktopRelease()` | POST | `/api/v1/admin/desktop-releases/current` | — | {platform, ..., confirmSetCurrent} |
| `setDesktopMinimumBuild()` | PUT | `/api/v1/admin/desktop-releases/minimum-build` | — | JSON 对象（调用方传入） |
| `setHostedAgentSuperBridgeRoute()` | POST | `/api/v1/admin/hosted-agents/super-bridge-route` | — | JSON 对象（调用方传入） |
| `setHostedAppTiDBInstanceState()` | POST | `/api/v1/admin/hosted-app-tidb-pool` | — | {action, instanceId, state} |
| `setServerFeature()` | PATCH | `/api/v1/admin/servers/{serverSlug}/features` | — | ConditionalExpression |
| `setServerKbStorageLimit()` | PATCH | `/api/v1/admin/servers/{serverSlug}/kb-storage-limit` | — | {limitBytes} |
| `setServerSsoEntitlement()` | PATCH | `/api/v1/admin/servers/{serverSlug}/sso-entitlement` | — | {enabled} |
| `settlePowerpackCall()` | POST | `/api/v1/admin/powerpack/settlements/{param1}/settle` | — | JSON 对象（调用方传入） |
| `submitPluginRelease()` | POST | `/api/v1/admin/plugin-releases/submit` | — | JSON 对象（调用方传入） |
| `testHostedHostConnection()` | POST | `/api/v1/admin/hosted-agents/hosts/test` | — | JSON 对象（调用方传入） |
| `testLighthouseConnection()` | GET | `/api/v1/admin/hosted-agents/cloud-hosts` | — | — |
| `testOpsAlerts()` | POST | `/api/v1/admin/ops-alerts/test` | — | — |
| `translateReleaseNote()` | POST | `/api/v1/admin/release-notes/{param1}/translate` | — | JSON 对象（调用方传入） |
| `translateWhatsNewCard()` | POST | `/api/v1/admin/whats-new-cards/translate` | — | JSON 对象（调用方传入） |
| `triggerComputerDaemonUpgrade()` | POST | `/api/v1/admin/computers/{param1}/daemon-upgrade` | — | — |
| `updateAgentModel()` | PUT | `/api/v1/admin/agent-models/{param1}` | — | JSON 对象（调用方传入） |
| `updateClientProduct()` | PUT | `/api/v1/admin/client-products/{param1}` | — | JSON 对象（调用方传入） |
| `updateConfig()` | PUT | `/api/v1/admin/config/{param1}` | — | {value, expectedVersion} |
| `updateConfigGroup()` | PUT | `/api/v1/admin/config/groups/{param1}` | — | {values} |
| `updateDisasterBackup()` | PATCH | `/api/v1/admin/disaster-backup` | — | JSON 对象（调用方传入） |
| `updateHostedAgentConfig()` | PATCH | `/api/v1/admin/hosted-agents` | — | JSON 对象（调用方传入） |
| `updateHostedAgentProfile()` | PUT | `/api/v1/admin/hosted-agents/profiles/{param1}` | — | JSON 对象（调用方传入） |
| `updateHostedAppBillingConfig()` | PATCH | `/api/v1/admin/hosted-app-billing` | — | JSON 对象（调用方传入） |
| `updateModelGateway()` | PATCH | `/api/v1/admin/model-gateway` | — | JSON 对象（调用方传入） |
| `updateOperator()` | PATCH | `/api/v1/admin/operators/{param1}` | — | JSON 对象（调用方传入） |
| `updateOperatorRole()` | PATCH | `/api/v1/admin/operator-roles/{param1}` | — | JSON 对象（调用方传入） |
| `updateOpsAlerts()` | PATCH | `/api/v1/admin/ops-alerts` | — | JSON 对象（调用方传入） |
| `updatePowerpackRetailPrice()` | PUT | `/api/v1/admin/powerpack/retail-prices/{param1}` | — | JSON 对象（调用方传入） |
| `updateWhatsNewCard()` | PUT | `/api/v1/admin/whats-new-cards/{param1}` | — | JSON 对象（调用方传入） |
| `upgradeSuperBridgeClientsBatch()` | POST | `/api/v1/admin/super-bridge/upgrade-clients` | — | JSON 对象（调用方传入） |
| `uploadAndroidRelease()` | POST | `/api/v1/admin/android-releases` | versionName, versionCode, file | — |
| `uploadWhatsNewCardImage()` | POST | `/api/v1/admin/whats-new-cards/images` | image | — |
| `uploadWhatsNewCardMedia()` | POST | `/api/v1/admin/whats-new-cards/media` | file | — |
| `verifyCloudDesk()` | POST | `/api/v1/admin/config/clouddesk/verify` | — | — |
| `verifyUserEmail()` | POST | `/api/v1/admin/users/{userId}/verify-email` | — | — |

### agentOperatorsApi

来源 chunk：`0cqv8jwhzptmb.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `change()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/operators` | — | {userId, action} |
| `list()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/operators` | — | — |

### agentsApi

来源 chunk：`0cqv8jwhzptmb.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `cancelReminder()` | POST | `/api/v1/servers/{serverSlug}/reminders/{reminderId}/cancel` | — | {} |
| `create()` | POST | `/api/v1/servers/{serverSlug}/agents` | — | JSON 对象（调用方传入） |
| `createJob()` | POST | `/api/v1/servers/{serverSlug}/agents/create-jobs` | — | JSON 对象（调用方传入） |
| `dmCapabilities()` | GET | `/api/v1/servers/{serverSlug}/agents/dm-capabilities` | ids | — |
| `getChannels()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/channels` | — | — |
| `getCreateJob()` | GET | `/api/v1/servers/{serverSlug}/agents/create-jobs/{jobId}` | — | — |
| `getDmPolicy()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/dm-policy` | — | — |
| `getDms()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/dms` | — | — |
| `getOwnerTransferImpact()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/owner-transfer-impact` | nextOwnerUserId | — |
| `getUsage()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/usage` | session | — |
| `hostedAvailability()` | GET | `/api/v1/servers/{serverSlug}/agents/hosted-availability` | — | — |
| `hostedPrice()` | GET | `/api/v1/servers/{serverSlug}/agents/hosted-price` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/agents` | — | — |
| `listActivities()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/activities` | before, limit | — |
| `listDeliveries()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/deliveries` | messageId, limit | — |
| `listMcpConfigTools()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/mcp-configs/tools` | — | {name, scope, fileName} |
| `listReminderEvents()` | GET | `/api/v1/servers/{serverSlug}/reminders/{reminderId}/log` | — | — |
| `listReminders()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/reminders` | status, all, limit | — |
| `listVisibleReminders()` | GET | `/api/v1/servers/{serverSlug}/reminders` | ownerAgentId, status, all, limit, cursor | — |
| `listWorkspace()` | GET | `/api/v1/servers/{serverSlug}/agents` | view=workspace | — |
| `observeReminder()` | POST | `/api/v1/servers/{serverSlug}/reminders/{reminderId}/observe` | — | {} |
| `organizationDmCapabilities()` | GET | `/api/v1/servers/{serverSlug}/agents/dm-capabilities` | — | — |
| `presence()` | POST | `/api/v1/servers/{serverSlug}/agents/presence` | — | {agentIds} |
| `querySkills()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/skills` | — | — |
| `queryWorkspace()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/workspace` | dirPath, includeHidden | — |
| `readWorkspaceFile()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/workspace/read` | path | — |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/agents/{agentId}` | — | — |
| `removeFromChannel()` | DELETE | `/api/v1/servers/{serverSlug}/agents/{agentId}/channels/{channelId}` | — | — |
| `requestDmAccess()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/dm-access-requests` | — | — |
| `reset()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/reset` | — | — |
| `restoreHostedArchive()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/start` | — | {restoreArchived} |
| `runLifecycleAction()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/lifecycle-actions` | — | {action, ...} |
| `scanMcpConfigs()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/mcp-configs` | — | — |
| `scheduleReminder()` | POST | `/api/v1/servers/{serverSlug}/reminders` | — | JSON 对象（调用方传入） |
| `snoozeReminder()` | POST | `/api/v1/servers/{serverSlug}/reminders/{reminderId}/snooze` | — | JSON 对象（调用方传入） |
| `start()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/start` | — | LogicalExpression |
| `stop()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/stop` | — | — |
| `update()` | PATCH | `/api/v1/servers/{serverSlug}/agents/{agentId}` | — | JSON 对象（调用方传入） |
| `updateChannels()` | PATCH | `/api/v1/servers/{serverSlug}/agents/{agentId}/channels` | — | JSON 对象（调用方传入） |
| `updateDmPolicy()` | PATCH | `/api/v1/servers/{serverSlug}/agents/{agentId}/dm-policy` | — | JSON 对象（调用方传入） |
| `updateReminder()` | PATCH | `/api/v1/servers/{serverSlug}/reminders/{reminderId}` | — | JSON 对象（调用方传入） |

### agentVaultClient

来源 chunk：`0fmj1u96wkcyw.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `grant()` | PUT | `/api/v1/servers/{serverSlug}/agents/{agentId}/vault-grants` | — | {ref} |
| `list()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/vault-grants` | — | — |
| `revoke()` | DELETE | `/api/v1/servers/{serverSlug}/agents/{agentId}/vault-grants/{grantId}` | — | — |

### api

来源 chunk：`01ilp8f62xqb_.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `acceptInvite()` | POST | `/api/v1/invites/{inviteId}/accept` | — | — |
| `acceptOnboardingInvite()` | POST | `/api/v1/onboarding/invites/{inviteId}/accept` | — | — |
| `cancelCloudSubscriptionRenewal()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-subscription/cancel` | — | {cloudHostingPreference} |
| `createCloudCheckout()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-checkout` | — | JSON 对象（调用方传入） |
| `createCloudSubscriptionPortalSession()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-subscription/portal` | — | — |
| `createInvite()` | POST | `/api/v1/servers/{serverSlug}/invites` | — | JSON 对象（调用方传入） |
| `createInviteBatch()` | POST | `/api/v1/servers/{serverSlug}/invites` | — | JSON 对象（调用方传入） |
| `createServer()` | POST | `/api/v1/servers` | — | JSON 对象（调用方传入） |
| `deleteServer()` | DELETE | `/api/v1/servers/{serverSlug}` | — | — |
| `dismissCreditMigrationBanner()` | POST | `/api/v1/servers/{serverSlug}/billing/credit-migration-banner` | — | {batchId} |
| `dismissRunwayAlert()` | POST | `/api/v1/servers/{serverSlug}/billing/runway-alert` | — | JSON 对象（调用方传入） |
| `finishOnboarding()` | PUT | `/api/v1/servers/{serverSlug}/onboarding/{step}` | — | JSON 对象（调用方传入） |
| `getBillingProfile()` | GET | `/api/v1/servers/{serverSlug}/billing/profile` | — | — |
| `getCloudBillingState()` | GET | `/api/v1/servers/{serverSlug}/billing/cloud-subscription` | — | — |
| `getCreditMigrationBanner()` | GET | `/api/v1/servers/{serverSlug}/billing/credit-migration-banner` | — | — |
| `getCreditUsage()` | GET | `/api/v1/servers/{serverSlug}/billing/credit-usage` | range, from, to, agentId, agentIds, timeZone | — |
| `getExtraCreditEntries()` | GET | `/api/v1/servers/{serverSlug}/billing/extra-credits` | — | — |
| `getMemberStats()` | GET | `/api/v1/servers/{serverSlug}/members/{memberId}/stats` | — | — |
| `getRealtimeCreditConsumption()` | GET | `/api/v1/servers/{serverSlug}/billing/credit-usage/realtime` | — | — |
| `getRunwayAlert()` | GET | `/api/v1/servers/{serverSlug}/billing/runway-alert` | — | — |
| `getServer()` | GET | `/api/v1/servers/{serverSlug}` | — | — |
| `getServerDeletionProtection()` | GET | `/api/v1/servers/{serverSlug}/deletion-protection` | — | — |
| `getServerMemberProfile()` | GET | `/api/v1/servers/{serverSlug}/profile` | — | — |
| `getServersUnreadSummary()` | GET | `/api/v1/servers/unread-summary` | — | — |
| `getTeamSubscription()` | GET | `/api/v1/servers/{serverSlug}/billing/team-subscription` | — | — |
| `listChannels()` | GET | `/api/v1/servers/{serverSlug}/channels` | — | — |
| `listInvites()` | GET | `/api/v1/servers/{serverSlug}/invites` | — | — |
| `listMembers()` | GET | `/api/v1/servers/{serverSlug}/members` | — | — |
| `listOnboardingInvites()` | GET | `/api/v1/onboarding/invites` | — | — |
| `listServers()` | GET | `/api/v1/servers` | — | — |
| `listSyfoServers()` | GET | `/api/v1/servers` | clientProduct=syfo | — |
| `previewCloudSubscriptionSwitch()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-subscription/switch-preview` | — | JSON 对象（调用方传入） |
| `previewInvite()` | GET | `/api/v1/invites/{inviteId}` | — | — |
| `reconcileCloudCheckoutSession()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-checkout/reconcile` | — | {checkoutSessionId} |
| `removeMember()` | DELETE | `/api/v1/servers/{serverSlug}/members/{memberId}` | — | — |
| `resetServerMemberAvatar()` | DELETE | `/api/v1/servers/{serverSlug}/profile/avatar` | — | — |
| `resumeCloudSubscriptionRenewal()` | POST | `/api/v1/servers/{serverSlug}/billing/cloud-subscription/resume` | — | — |
| `retryBillingProfileStripeSync()` | POST | `/api/v1/servers/{serverSlug}/billing/profile/retry` | — | — |
| `revokeInvite()` | DELETE | `/api/v1/servers/{serverSlug}/invites/{inviteId}` | — | — |
| `setServerMemberDisplayName()` | PATCH | `/api/v1/servers/{serverSlug}/profile` | — | {displayName} |
| `submitInviteRequest()` | POST | `/api/v1/servers/{serverSlug}/invite-requests` | — | JSON 对象（调用方传入） |
| `updateBillingProfile()` | PUT | `/api/v1/servers/{serverSlug}/billing/profile` | — | JSON 对象（调用方传入） |
| `updateCloudHostingPreference()` | PATCH | `/api/v1/servers/{serverSlug}/billing/cloud-subscription` | — | {cloudHostingPreference} |
| `updateMemberRole()` | PATCH | `/api/v1/servers/{serverSlug}/members/{memberId}` | — | {role} |
| `updateServer()` | PATCH | `/api/v1/servers/{serverSlug}` | — | JSON 对象（调用方传入） |

### approvalsApi

来源 chunk：`0.z.m9cl1n~-6.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `list()` | GET | `/api/v1/servers/{serverSlug}/approvals` | view, limit | — |
| `markResultSeen()` | POST | `/api/v1/servers/{serverSlug}/approvals/{approvalId}/seen` | — | {resultStatus} |
| `markSeen()` | POST | `/api/v1/servers/{serverSlug}/approvals/{approvalId}/seen` | — | — |
| `resolve()` | POST | `/api/v1/servers/{serverSlug}/approvals/{approvalId}/resolve` | — | {decision, ..., ...} |
| `summary()` | GET | `/api/v1/servers/{serverSlug}/approvals/summary` | — | — |

### artifactsApi

来源 chunk：`11e7wbuj~~ebd.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `archive()` | DELETE | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}` | — | — |
| `declare()` | POST | `/api/v1/servers/{serverSlug}/artifacts` | — | JSON 对象（调用方传入） |
| `get()` | GET | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/artifacts` | messageId, taskId, channelId, sort, order, archived, includeThreads | — |
| `listGlobal()` | GET | `/api/v1/servers/{serverSlug}/artifacts` | scope, cursor, limit, query, type, sourceChannelId, sourceThreadChannelId, ownerPrincipalId, favorite, includeUnjoinedPublic, sendableOnly, includeFacets, facetsOnly | — |
| `localAction()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/local-action` | — | {action} |
| `permanentDelete()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/permanent-delete` | — | — |
| `publishShare()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/share` | — | {mode, ...} |
| `requestCopy()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/copy` | — | — |
| `restore()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/restore` | — | — |
| `revise()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/versions` | — | {attachmentId, expectedVersionSeq} |
| `revokeShare()` | DELETE | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/share` | — | — |
| `setFavorite()` | GET | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/favorite` | — | — |
| `shareStatus()` | GET | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/share` | — | — |
| `updateShare()` | PATCH | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/share` | — | {mode, ...} |
| `versions()` | GET | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/versions` | — | — |

### attachmentsApi

来源 chunk：`03h0h-yri4xs..js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `discard()` | DELETE | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}` | — | — |
| `get()` | GET | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}` | — | — |
| `getPolicy()` | GET | `/api/v1/attachments/policy` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/messages/{messageId}/attachments` | — | — |
| `listFiles()` | GET | `/api/v1/servers/{serverSlug}/attachments` | channelId, limit, query, type, cursor, sort, order | — |
| `publishShare()` | POST | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}/share` | — | — |
| `register()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/attachments` | — | JSON 对象（调用方传入） |
| `registerChannel()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/attachments` | — | JSON 对象（调用方传入） |
| `registerServer()` | POST | `/api/v1/servers/{serverSlug}/attachments/server` | — | JSON 对象（调用方传入） |
| `requestUploadUrl()` | POST | `/api/v1/servers/{serverSlug}/attachments/upload-url` | — | JSON 对象（调用方传入） |
| `revokeShare()` | DELETE | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}/share` | — | — |
| `shareStatus()` | GET | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}/share` | — | — |

### channelsApi

来源 chunk：`0i.vj1yn3x24..js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `addMember()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/members` | — | JSON 对象（调用方传入） |
| `archive()` | PATCH | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | {archived} |
| `clearHistory()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/history-clear` | — | — |
| `create()` | POST | `/api/v1/servers/{serverSlug}/channels` | — | JSON 对象（调用方传入） |
| `decideJoinRequest()` | POST | `/api/v1/servers/{serverSlug}/channel-join-requests/{param2}/decision` | — | {decision} |
| `get()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | — |
| `getHistoryClear()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/history-clear` | — | — |
| `getUncoalesced()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | — |
| `join()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/join` | — | — |
| `leave()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/leave` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/channels` | includeThreads | — |
| `listArchived()` | GET | `/api/v1/servers/{serverSlug}/channels` | archived=only | — |
| `listJoinRequests()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/join-requests` | state=pending | — |
| `listMembers()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/members` | — | — |
| `listUncoalesced()` | GET | `/api/v1/servers/{serverSlug}/channels` | includeThreads=false | — |
| `markAllRead()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/read-all` | — | — |
| `markRead()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/read` | — | {lastReadSeq} |
| `ownOrganizations()` | GET | `/api/v1/users/me/channels/{channelId}/organizations` | — | — |
| `regenerateJoinCode()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/join-code/regenerate` | — | — |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | — |
| `removeMember()` | DELETE | `/api/v1/servers/{serverSlug}/channels/{channelId}/members` | — | JSON 对象（调用方传入） |
| `setMemberRole()` | PATCH | `/api/v1/servers/{serverSlug}/channels/{channelId}/members` | — | {userId, role, ...} |
| `setNotificationLevel()` | PUT | `/api/v1/servers/{serverSlug}/channels/{channelId}/notification-level` | — | {level} |
| `unarchive()` | PATCH | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | {archived} |
| `undoClearHistory()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/history-clear/undo` | — | JSON 对象（调用方传入） |
| `update()` | PATCH | `/api/v1/servers/{serverSlug}/channels/{channelId}` | — | JSON 对象（调用方传入） |

### channelWebhookEndpointsApi

来源 chunk：`09.zbxd069mvs.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `auditLog()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/audit-log` | — | — |
| `callLog()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/call-log` | — | — |
| `create()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints` | — | JSON 对象（调用方传入） |
| `disable()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/disable` | — | — |
| `enable()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/enable` | — | — |
| `get()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}` | — | — |
| `identities()` | GET | `/api/v1/servers/{serverSlug}/webhook-endpoint-identities` | ids= | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints` | — | — |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}` | — | — |
| `revokeSecret()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/revoke-secret` | — | — |
| `rotateSecret()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}/rotate-secret` | — | — |
| `update()` | PATCH | `/api/v1/servers/{serverSlug}/channels/{channelId}/webhook-endpoints/{endpointId}` | — | JSON 对象（调用方传入） |

### cloudAgentRequestsApi

来源 chunk：`0cqv8jwhzptmb.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `create()` | POST | `/api/v1/servers/{serverSlug}/agents/cloud-requests` | — | {..., ..., body, purpose, approverUserId} |

### collaborationContactsApi

来源 chunk：`0i.vj1yn3x24..js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `acceptLink()` | POST | `/api/v1/contact-links/{linkId}/accept` | — | {organizationId} |
| `acceptRequest()` | POST | `/api/v1/users/me/contact-requests/{requestId}/accept` | — | {organizationId} |
| `addSelfIdentities()` | POST | `/api/v1/servers/{serverSlug}/collaboration-contacts/self-identities` | — | JSON 对象（调用方传入） |
| `get()` | GET | `/api/v1/servers/{serverSlug}/collaboration-contacts/` | organizationId= | — |
| `getLink()` | GET | `/api/v1/servers/{serverSlug}/collaboration-contact-link` | — | — |
| `getSelfIdentityAuto()` | GET | `/api/v1/users/me/self-identity-contacts` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/collaboration-contacts` | — | — |
| `listSelfIdentities()` | GET | `/api/v1/servers/{serverSlug}/collaboration-contacts/self-identities` | — | — |
| `previewLink()` | GET | `/api/v1/contact-links/{linkId}` | — | — |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/collaboration-contacts/` | organizationId= | — |
| `resetLink()` | POST | `/api/v1/servers/{serverSlug}/collaboration-contact-link` | — | — |
| `sendRequests()` | POST | `/api/v1/servers/{serverSlug}/collaboration-contacts` | — | JSON 对象（调用方传入） |
| `setSelfIdentityAuto()` | PUT | `/api/v1/users/me/self-identity-contacts` | — | {auto} |
| `withdrawRequest()` | DELETE | `/api/v1/servers/{serverSlug}/collaboration-contact-requests/{param2}` | — | — |

### connectedAppsApi

来源 chunk：`0h~1nlg7uisig.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `disconnect()` | DELETE | `/api/v1/users/me/connected-apps/{appId}` | — | — |
| `list()` | GET | `/api/v1/users/me/connected-apps` | — | — |

### contentTranslationApi

来源 chunk：`0sw8opd40thl6.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `translateArtifact()` | POST | `/api/v1/servers/{serverSlug}/artifacts/{artifactId}/translation` | — | JSON 对象（调用方传入） |
| `translateArtifactCards()` | POST | `/api/v1/servers/{serverSlug}/artifacts/translation/cards` | — | JSON 对象（调用方传入） |

### createVaultHttpClient

来源 chunk：`0fmj1u96wkcyw.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `createVaultHttpClient()` | POST,PATCH,PUT,DELETE | `/api/v1/servers//agents` ; `/api/v1/servers//vault/provisionable-secrets` | scope | JSON 对象（调用方传入） ; JSON 对象（调用方传入） ; {agentId} |

### creditInvitationsApi

来源 chunk：`0ttyyubnu336i.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `binding()` | GET | `/api/v1/servers/{serverSlug}/credit-invitation-binding` | — | — |
| `preview()` | GET | `/api/v1/credit-invitation-codes/{code}/preview` | — | — |
| `redeem()` | POST | `/api/v1/servers/{serverSlug}/credit-invitation-redemptions` | — | {code} |
| `registration()` | GET | `/api/v1/servers/{serverSlug}/registration-credit-invitation` | — | — |
| `resumeRegistration()` | POST | `/api/v1/servers/{serverSlug}/registration-credit-invitation` | — | — |

### dmsApi

来源 chunk：`0i.vj1yn3x24..js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `openOrCreate()` | POST | `/api/v1/servers/{serverSlug}/dms` | — | JSON 对象（调用方传入） |

### hostedAppsApi

来源 chunk：`09.zbxd069mvs.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `acceptShare()` | PUT | `/api/v1/servers/{serverSlug}/apps/{appId}/shared-favorite` | messageId | — |
| `access()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/access` | — | — |
| `addAccessGrant()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/access/grants` | — | {email} |
| `addDeveloper()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/developers` | — | JSON 对象（调用方传入） |
| `addDomain()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/domains` | — | {domain} |
| `addViewer()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/viewers` | — | {userId} |
| `billing()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/billing` | — | — |
| `billingActionEligibility()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/billing/action-eligibility` | action | — |
| `cancelOperation()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/operations/{param3}/cancel` | — | {} |
| `confirmOperation()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/operations/{param3}/confirm` | — | {} |
| `createDatabaseRecord()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables/{param3}/records` | — | JSON 对象（调用方传入） |
| `defaultDomain()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/domains/default` | — | — |
| `deleteDatabaseRecord()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables/{param3}/records` | — | JSON 对象（调用方传入） |
| `deployment()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/deployments/{param3}` | — | — |
| `deployments()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/deployments` | cursor, limit | — |
| `get()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/apps` | sourceChannelId | — |
| `listAccessGrants()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/access/grants` | — | — |
| `listDatabaseTables()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables` | — | — |
| `listDevelopers()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/developers` | — | — |
| `listDomains()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/domains` | — | — |
| `listEnv()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/env` | scope={param3} | — |
| `listForChannel()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/apps` | — | — |
| `listViewers()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/viewers` | — | — |
| `operationCardState()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/operation-card-state` | messageId | — |
| `operationLogs()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/operations/{param3}/logs` | — | — |
| `operations()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/operations` | cursor, limit | — |
| `prepareDelete()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}` | — | JSON 对象（调用方传入） |
| `prepareDeploy()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/deploys` | — | {..., confirm} |
| `prepareRollback()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/rollback` | — | {versionId} |
| `prepareRuntimeAction()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/runtime` | — | {action} |
| `previewPolicy()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/preview-policy` | — | — |
| `readDatabaseTableRows()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables/{param3}/rows` | limit, offset, sort, order | — |
| `readDatabaseTableSchema()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables/{param3}/schema` | — | — |
| `refreshDomain()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/domains/{param3}/refresh` | — | — |
| `refreshHead()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/repository/head` | — | — |
| `removeDeveloper()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/developers/{param3}` | — | — |
| `removeDomain()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/domains/{param3}` | — | — |
| `removeShareFavorite()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/shared-favorite` | messageId | — |
| `removeViewer()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/viewers/{param3}` | — | — |
| `resetBasicAuth()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/access/basic-auth/reset` | — | {} |
| `revealDatabaseConnectionSecret()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/database/connection-secret` | — | {} |
| `revokeAccessGrant()` | DELETE | `/api/v1/servers/{serverSlug}/apps/{appId}/access/grants/{param3}` | — | — |
| `runtime()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/runtime` | — | — |
| `setAccess()` | PUT | `/api/v1/servers/{serverSlug}/apps/{appId}/access` | — | {level, ...} |
| `setDefaultDomain()` | PATCH | `/api/v1/servers/{serverSlug}/apps/{appId}/domains/default` | — | {prefix} |
| `setEnv()` | PATCH | `/api/v1/servers/{serverSlug}/apps/{appId}/env` | — | {variables} |
| `setFavorite()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/favorite` | — | — |
| `setSelectedUsers()` | PUT | `/api/v1/servers/{serverSlug}/apps/{appId}/access/selected-users` | — | {selectedUserIds, selectedUserEmails} |
| `share()` | POST | `/api/v1/servers/{serverSlug}/apps/{appId}/shares` | — | {targetChannelId} |
| `shareFavoriteState()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/shared-favorite` | messageId | — |
| `transferOwner()` | PATCH | `/api/v1/servers/{serverSlug}/apps/{appId}` | — | {ownerUserId, removeFormerOwnerAccess} |
| `updateDatabaseRecord()` | PATCH | `/api/v1/servers/{serverSlug}/apps/{appId}/database/tables/{param3}/records` | — | JSON 对象（调用方传入） |
| `updateDescription()` | PATCH | `/api/v1/servers/{serverSlug}/apps/{appId}` | — | {description} |
| `versions()` | GET | `/api/v1/servers/{serverSlug}/apps/{appId}/versions` | — | — |

### inboxApi

来源 chunk：`0.z.m9cl1n~-6.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `event()` | GET | `/api/v1/servers/{serverSlug}/inbox` | projection, eventId, filter, reason | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/inbox` | filter, before, limit, doneBefore, doneBeforeKey, groupBefore, groupBeforeKey, reason, omit | — |
| `markGroupDone()` | POST | `/api/channels/threads/done` | — | {serverSlug, groupKey} |
| `markGroupRead()` | POST | `/api/v1/servers/{serverSlug}/inbox` | action=mark-read-v2 | {groupKey, throughEventId, snapshotToken} |
| `markRead()` | POST | `/api/v1/servers/{serverSlug}/inbox` | action=mark-read-v2 | {snapshotToken} |
| `summary()` | GET | `/api/v1/servers/{serverSlug}/inbox` | projection, reason | — |
| `unmarkGroupDone()` | DELETE | `/api/channels/threads/done` | — | {serverSlug, groupKey} |
| `unread()` | GET | `/api/v1/servers/{serverSlug}/inbox` | projection, reason | — |

### loginAlertsApi

来源 chunk：`01ilp8f62xqb_.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `signOutDevice()` | POST | `/api/v1/users/me/login-alerts/{param1}/sign-out-device` | — | — |

### machinesApi

来源 chunk：`0cqv8jwhzptmb.js`, `0u~0ifpssilp0.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `cancelRuntimeAuthSession()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-auth/{param3}/cancel` | — | — |
| `checkDaemonUpdate()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/daemon-update/check` | — | — |
| `create()` | POST | `/api/v1/servers/{serverSlug}/machines` | — | JSON 对象（调用方传入） |
| `detectRuntimeModels()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-models` | — | {runtime, ...} |
| `get()` | GET | `/api/v1/servers/{serverSlug}/machines/{machineId}` | — | — |
| `getHostedRuntime()` | GET | `/api/v1/servers/{serverSlug}/machines/{machineId}/hosted-runtime` | — | — |
| `getRuntimeAuthSession()` | GET | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-auth/{param3}` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/machines` | — | — |
| `refreshRuntimeAccountUsage()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-account-usage/refresh` | — | LogicalExpression |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/machines/{machineId}` | — | — |
| `restartHostedComputer()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/hosted-runtime` | — | — |
| `revokeKey()` | DELETE | `/api/v1/servers/{serverSlug}/machines/{machineId}/daemon-api-key` | — | — |
| `rotateKey()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/daemon-api-key` | — | — |
| `runAgentLifecycleBatch()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/agents/lifecycle-actions` | — | JSON 对象（调用方传入） |
| `runDaemonUpgrade()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/daemon-update/upgrade` | — | — |
| `scanMcpConfigs()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/mcp-configs` | — | — |
| `setAgentCreatePolicy()` | PUT | `/api/v1/servers/{serverSlug}/machines/{machineId}/agent-create-policy` | — | JSON 对象（调用方传入） |
| `startRuntimeAuthLogin()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-auth/login` | — | JSON 对象（调用方传入） |
| `submitRuntimeAuthInput()` | POST | `/api/v1/servers/{serverSlug}/machines/{machineId}/runtime-auth/{param3}/input` | — | {input} |
| `update()` | PATCH | `/api/v1/servers/{serverSlug}/machines/{machineId}` | — | JSON 对象（调用方传入） |

### mcpConnectionsApi

来源 chunk：`0fmj1u96wkcyw.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `bindAgentConnection()` | POST | `/api/v1/servers/{serverSlug}/agents/{agentId}/mcp-bindings` | — | {connectionId} |
| `createConnection()` | POST | `/api/v1/servers/{serverSlug}/mcp-connections` | — | JSON 对象（调用方传入） |
| `listAgentBindings()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/mcp-bindings` | — | — |
| `listConnections()` | GET | `/api/v1/servers/{serverSlug}/mcp-connections` | — | — |
| `revokeAgentBinding()` | DELETE | `/api/v1/servers/{serverSlug}/agents/{agentId}/mcp-bindings/{param3}` | — | — |
| `revokeConnection()` | DELETE | `/api/v1/servers/{serverSlug}/mcp-connections/{connectionId}` | — | — |
| `testConnection()` | POST | `/api/v1/servers/{serverSlug}/mcp-connections/{connectionId}/test` | — | — |
| `updateConnection()` | PATCH | `/api/v1/servers/{serverSlug}/mcp-connections/{connectionId}` | — | JSON 对象（调用方传入） |

### messagesApi

来源 chunk：`0_afd1we91ksq.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `commitActionCard()` | POST | `/api/v1/servers/{serverSlug}/action-cards/{param2}/commit` | — | {..., ..., ...} |
| `declineActionCard()` | POST | `/api/v1/servers/{serverSlug}/action-cards/{param2}/decline` | — | — |
| `deliveryOutcome()` | GET | `/api/v1/servers/{serverSlug}/messages/{messageId}/delivery-outcome` | — | — |
| `edit()` | PATCH | `/api/v1/servers/{serverSlug}/messages/{messageId}` | — | JSON 对象（调用方传入） |
| `get()` | GET | `/api/v1/servers/{serverSlug}/messages/{messageId}` | — | — |
| `getAgentCreateProgress()` | GET | `/api/v1/servers/{serverSlug}/action-cards/{param2}/commit` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/messages` | limit, beforeSeq, afterSeq, threadReplies | — |
| `recall()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/recall` | — | {} |
| `remove()` | DELETE | `/api/v1/servers/{serverSlug}/messages/{messageId}` | — | — |
| `resolveForwardSource()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/messages/{messageId}/forward-source` | — | JSON 对象（调用方传入） |
| `restore()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/restore` | — | — |
| `send()` | POST | `/api/v1/servers/{serverSlug}/channels/{channelId}/messages` | — | {..., messageType, clientSendKey} |
| `translate()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/translation` | — | {..., mode} |

### PublicThreadShareClient

来源 chunk：`0mgsfc_ermew1.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `PublicThreadShareClient()` | GET | `/api/public/thread-shares/` | artifact, if-none-match | — |

### savedMessagesApi

来源 chunk：`11e7wbuj~~ebd.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `list()` | GET | `/api/v1/servers/{serverSlug}/saved-messages` | limit | — |
| `save()` | POST | `/api/v1/servers/{serverSlug}/saved-messages` | — | {messageId, ...} |
| `unsave()` | DELETE | `/api/v1/servers/{serverSlug}/saved-messages/{savedMessageId}` | — | — |

### searchApi

来源 chunk：`0.5ywgnws1czk.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `query()` | GET | `/api/v1/servers/{serverSlug}/search` | q, type, mode, sort, channelId, includeArchived, topLevelOnly, includeTaskNumberResult, sender, after, before, limit, offset | — |

### sidebarPreferencesApi

来源 chunk：`0.5ywgnws1czk.js`, `05djf4guch9ui.js`, `14~hv.14xj-bx.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `get()` | GET | `/api/v1/servers/{serverSlug}/sidebar-preferences` | — | — |
| `patch()` | PATCH | `/api/v1/servers/{serverSlug}/sidebar-preferences` | — | JSON 对象（调用方传入） |

### stickersApi

来源 chunk：`0vytuia~zs.5x.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `addFromAttachment()` | POST | `/api/v1/servers/{serverSlug}/attachments/{attachmentId}/sticker` | — | JSON 对象（调用方传入） |
| `list()` | GET | `/api/v1/users/me/stickers` | — | — |
| `moveToFront()` | POST | `/api/v1/users/me/stickers/move-to-front` | — | JSON 对象（调用方传入） |
| `remove()` | POST | `/api/v1/users/me/stickers/delete` | — | JSON 对象（调用方传入） |
| `rename()` | PATCH | `/api/v1/users/me/stickers/{stickerId}` | — | {name} |
| `restore()` | POST | `/api/v1/users/me/stickers/restore` | — | JSON 对象（调用方传入） |
| `upload()` | POST | `/api/v1/users/me/stickers` | file, name | — |

### tasksApi

来源 chunk：`01sbsno-tcjrw.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `assign()` | PUT | `/api/v1/servers/{serverSlug}/tasks/{taskId}/assignee` | — | {assignee} |
| `assigneeCandidates()` | GET | `/api/v1/servers/{serverSlug}/tasks/{taskId}/assignee` | — | — |
| `assignees()` | GET | `/api/v1/servers/{serverSlug}/tasks/assignees` | channelId, scope, status, assignee, assigneeId, reviewer, sourceChannelId, blocked, q | — |
| `claim()` | POST | `/api/v1/servers/{serverSlug}/tasks/{taskId}/claim` | — | — |
| `convertMessage()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/task` | — | JSON 对象（调用方传入） |
| `counts()` | GET | `/api/v1/servers/{serverSlug}/tasks/counts` | channelId, scope, assignee, assigneeId, reviewer, sourceChannelId, blocked, q | — |
| `create()` | POST | `/api/v1/servers/{serverSlug}/tasks` | — | JSON 对象（调用方传入） |
| `delete()` | DELETE | `/api/v1/servers/{serverSlug}/tasks/{taskId}` | — | — |
| `get()` | GET | `/api/v1/servers/{serverSlug}/tasks/{taskId}` | — | — |
| `list()` | GET | `/api/v1/servers/{serverSlug}/tasks` | channelId, sort, dir, limit, cursor, scope, format, status, assignee, assigneeId, reviewer, sourceChannelId, blocked, q | — |
| `setStatus()` | PATCH | `/api/v1/servers/{serverSlug}/tasks/{taskId}/status` | — | {status} |
| `trace()` | GET | `/api/v1/servers/{serverSlug}/tasks/{taskId}/trace` | — | — |
| `unclaim()` | DELETE | `/api/v1/servers/{serverSlug}/tasks/{taskId}/claim` | — | — |
| `updateMetadata()` | PATCH | `/api/v1/servers/{serverSlug}/tasks/{taskId}` | — | JSON 对象（调用方传入） |
| `workflowSignals()` | GET | `/api/v1/servers/{serverSlug}/tasks/workflow-signals` | scope, channelId | — |

### threadsApi

来源 chunk：`169py44hcgh16.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `create()` | POST | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread` | — | — |
| `follow()` | PUT | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread` | — | — |
| `get()` | GET | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread` | limit, beforeSeq, afterSeq, targetMessageId | — |
| `listFollowed()` | GET | `/api/v1/servers/{serverSlug}/threads/followed` | limit | — |
| `listFollowers()` | GET | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread/followers` | — | — |
| `listForChannel()` | GET | `/api/v1/servers/{serverSlug}/channels/{channelId}/threads` | limit, cursor | — |
| `removeFollower()` | DELETE | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread/followers` | — | {principalId} |
| `unfollow()` | DELETE | `/api/v1/servers/{serverSlug}/messages/{messageId}/thread` | — | — |

### usageApi

来源 chunk：`01ilp8f62xqb_.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `agentSeries()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/usage/series` | tz, bucket, metric, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `agentSummary()` | GET | `/api/v1/servers/{serverSlug}/agents/{agentId}/usage/summary` | tz, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverAgents()` | GET | `/api/v1/servers/{serverSlug}/usage/agents` | tz, sort, order, locale, drillFrame, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverCloudDesktopRows()` | GET | `/api/v1/servers/{serverSlug}/usage/cloud-desktops` | tz, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverFrame()` | GET | `/api/v1/servers/{serverSlug}/usage/frame` | — | — |
| `serverMembers()` | GET | `/api/v1/servers/{serverSlug}/usage/members` | tz, order, locale, drillFrame, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverRealtimeCreditConsumption()` | GET | `/api/v1/servers/{serverSlug}/billing/credit-usage/realtime` | range, timeZone, host, frameWindowTo, from, to, agentIds | — |
| `serverSeries()` | GET | `/api/v1/servers/{serverSlug}/usage/series` | tz, bucket, metric, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverSummary()` | GET | `/api/v1/servers/{serverSlug}/usage/summary` | tz, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |
| `serverWebsiteRows()` | GET | `/api/v1/servers/{serverSlug}/usage/websites` | tz, locale, pageThrough, range, from, to, host, memberId, agentId, model | — |

### vaultCredentialRequestsApi

来源 chunk：`0vytuia~zs.5x.js`

| 函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `get()` | GET | `/api/v1/servers/{serverSlug}/vault/credential-requests/{param2}` | — | — |
| `getPrefill()` | GET | `/api/v1/servers/{serverSlug}/vault/credential-requests/{param2}/prefill` | — | — |
| `respond()` | POST | `/api/v1/servers/{serverSlug}/vault/credential-requests/{param2}/responses` | — | JSON 对象（调用方传入） |

## 三、其他独立接口函数（同一客户端包里的函数导出）

| 导出函数 | HTTP | 路径 | Query 参数 | Body 参数 |
| --- | --- | --- | --- | --- |
| `AttachmentPreviewHost()` | GET | `/api/v1/servers//channels//image-sequence` | anchorMessageId, cursor, direction | — |
| `CredentialComposerDialog()` | GET | `/api/v1/servers/requestFailed/vault/credential-requests` | — | — |
| `GlobalSessionProvider()` | POST | `/api/v1/users/me/devices/current` | — | — |
| `RealtimeSubscriberProvider()` | POST | `/api/v1/realtime/ws-ticket` | ticket, lastEventId | {type} ; {serverId} |
| `UserMenu()` | GET | `/api/v1/admin/session` | — | — |
| `addEmail()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `addMaintainer()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/maintainers` | — | {userId} |
| `adjustServerCredits()` | POST | `/api/v1/admin/servers/{serverSlug}/credit-adjustments` | — | JSON 对象（调用方传入） |
| `adjustServerPermanentCredits()` | POST | `/api/v1/admin/servers/{serverSlug}/credit-adjustments` | — | JSON 对象（调用方传入） |
| `allowPluginSetupCard()` | POST | `/api/v1/servers/{serverSlug}/marketplace/setup-cards/{param2}/allow` | — | {connectionId} |
| `cancelAppRegistration()` | DELETE | `/api/v1/servers/{serverSlug}/plugin-connections/app-registrations/{param2}` | — | — |
| `cancelPublishRequest()` | DELETE | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/publish-request` | — | — |
| `cancelServerCloudSubscription()` | POST | `/api/v1/admin/servers/{serverSlug}/cloud-subscription/cancel` | — | JSON 对象（调用方传入） |
| `cancelServerEnterprisePlan()` | DELETE | `/api/v1/admin/servers/{serverSlug}/enterprise-plan` | — | JSON 对象（调用方传入） |
| `changePhone()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `clearServerCredits()` | POST | `/api/v1/admin/servers/{serverSlug}/credits/clear` | — | JSON 对象（调用方传入） |
| `completeSsoWithAuthenticatedUser()` | POST | `/api/auth/sso/completion/complete-authenticated` | — | {} |
| `completeSsoWithOtp()` | POST | `/api/auth/sso/completion/complete-otp` | — | JSON 对象（调用方传入） |
| `confirmAppRegistration()` | POST | `/api/v1/servers/{serverSlug}/plugin-connections/app-registrations/{param2}/confirm` | — | JSON 对象（调用方传入） |
| `confirmPluginAuthorizeCard()` | POST | `/api/v1/servers/{serverSlug}/marketplace/authorize-cards/{param2}/confirm` | — | — |
| `connectCustomPlugin()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/connect` | — | {secrets} |
| `connectCustomPluginWithAgentSecret()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/connect` | — | {reuseAgentSecret} |
| `createNativeMobilePushOpenController()` | POST | `/api/v1/mobile/push/installations` | Content-Type | a ; a ; JSON 对象（调用方传入） |
| `createPluginConnection()` | POST | `/api/v1/servers/{serverSlug}/plugin-connections` | — | JSON 对象（调用方传入） |
| `deleteCustomPlugin()` | DELETE | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}` | — | — |
| `discardPluginDraft()` | DELETE | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/draft` | — | — |
| `downloadServerStripePaymentsCsv()` | GET | `/api/v1/admin/servers/{serverSlug}/stripe-payments/export` | — | — |
| `enableSsoConfig()` | POST | `/api/v1/servers/{serverSlug}/sso-config/{param2}/` | — | — |
| `enrichFetchBreadcrumbWithRequestId()` | GET | `/api/` | — | — |
| `getAppRegistration()` | GET | `/api/v1/servers/{serverSlug}/plugin-connections/app-registrations/{param2}` | — | — |
| `getMarketplaceAgentHostGaps()` | GET | `/api/v1/servers/{serverSlug}/marketplace/agent-host-gaps` | — | — |
| `getMarketplaceAgentStatus()` | GET | `/api/v1/servers/{serverSlug}/marketplace/agent-status` | pluginIds, agentIds | — |
| `getMarketplaceCatalog()` | GET | `/api/v1/servers/{serverSlug}/marketplace/catalog` | q, category, source, locale, limit, offset | — |
| `getMarketplaceCatalogPlugin()` | GET | `/api/v1/servers/{serverSlug}/marketplace/catalog/{param2}` | locale | — |
| `getMarketplacePluginAgentInstall()` | GET | `/api/v1/servers/{serverSlug}/marketplace/plugins/{param2}/agent-install` | agentIds | — |
| `getMarketplacePluginAutoEnable()` | GET | `/api/v1/servers/{serverSlug}/marketplace/plugins/{param2}/auto-enable` | — | — |
| `getMarketplaceViewerStatus()` | GET | `/api/v1/servers/{serverSlug}/marketplace/viewer-status` | pluginIds | — |
| `getResourcePickerConfig()` | GET | `/api/v1/servers/{serverSlug}/plugins/{param2}/resource-picker-config` | cardId={param3} | — |
| `getServerClearCreditsPreview()` | GET | `/api/v1/admin/servers/{serverSlug}/credits/clear` | — | — |
| `getServerCloudSubscriptionCancelPreview()` | GET | `/api/v1/admin/servers/{serverSlug}/cloud-subscription/cancel` | — | — |
| `getServerCreditAdjustmentPreview()` | GET | `/api/v1/admin/servers/{serverSlug}/credit-adjustments/preview` | — | — |
| `getServerEnterpriseFinancials()` | GET | `/api/v1/admin/servers/{serverSlug}/enterprise-financials` | — | — |
| `grantPluginResource()` | POST | `/api/v1/servers/{serverSlug}/plugins/{param2}/granted-resources` | — | JSON 对象（调用方传入） |
| `inspectSsoCompletion()` | GET | `/api/auth/sso/completion` | — | — |
| `installPluginSetupCard()` | POST | `/api/v1/servers/{serverSlug}/marketplace/setup-cards/{param2}/install` | — | — |
| `installWebApiRequestIdFetchWrapper()` | GET | `/api/` | X-Request-Id | — |
| `isSyfoMeetAuthPage()` | GET | `/api/auth/oauth2/authorize` | — | — |
| `listCloudDesktopBillingCharges()` | GET | `/api/v1/admin/cloud-desktop-billing/charges` | — | — |
| `listCustomPlugins()` | GET | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins` | — | — |
| `listMaintainers()` | GET | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/maintainers` | — | — |
| `listPluginConnectionTypes()` | GET | `/api/v1/servers/{serverSlug}/plugin-connection-types` | — | — |
| `listPluginConnections()` | GET | `/api/v1/servers/{serverSlug}/plugin-connections` | — | — |
| `listServerCreditHistory()` | GET | `/api/v1/admin/servers/{serverSlug}/credit-history` | type, operator, from, to, hideAutomatic, cursor, limit | — |
| `listServerStripePayments()` | GET | `/api/v1/admin/servers/{serverSlug}/stripe-payments` | — | — |
| `manageServerEnterprisePlan()` | POST | `/api/v1/admin/servers/{serverSlug}/enterprise-plan` | — | JSON 对象（调用方传入） |
| `notifyAffectedUsers()` | POST | `/api/v1/servers//sso-config//notify-affected` | — | {operationId} |
| `oauthResumeForAuthPage()` | GET | `/api/auth/oauth2/authorize` | — | — |
| `openPluginAuthorizeCard()` | POST | `/api/v1/servers/{serverSlug}/marketplace/authorize-cards/{param2}/open` | — | — |
| `publishCustomPlugin()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/publish` | — | l |
| `putFeishuSpeakingIdentity()` | PUT | `/api/v1/servers/{serverSlug}/agents/{agentId}/feishu-speaking-identity` | — | JSON 对象（调用方传入） |
| `putMarketplacePluginAutoEnable()` | PUT | `/api/v1/servers/{serverSlug}/marketplace/plugins/{param2}/auto-enable` | — | {enabled} |
| `registrationSourceForAuthPage()` | GET | `/api/auth/oauth2/authorize` | — | — |
| `removeMaintainer()` | DELETE | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/maintainers/{param3}` | — | — |
| `removePhone()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `requestMarketplacePluginInstall()` | POST | `/api/v1/servers/{serverSlug}/marketplace/plugins/{param2}/install` | — | JSON 对象（调用方传入） |
| `requestOrganizationLoginRecovery()` | POST | `/api/auth/organization-login/recovery` | — | JSON 对象（调用方传入） |
| `resumeServerCloudSubscription()` | POST | `/api/v1/admin/servers/{serverSlug}/cloud-subscription/resume` | — | JSON 对象（调用方传入） |
| `revokePluginConnection()` | DELETE | `/api/v1/servers/{serverSlug}/plugin-connections/{connectionId}` | — | — |
| `saveCustomMcpPlugin()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins` | — | call |
| `sendAddEmailCode()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `sendPhoneCode()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `sendSsoOtp()` | POST | `/api/auth/sso/completion/send-otp` | — | JSON 对象（调用方传入） |
| `shouldUseVideoPoster()` | GET | `/api/public/thread-shares/` | — | — |
| `signInWithPhone()` | POST,GET | `/api/auth/phone-login{param1}` | — | LogicalExpression |
| `startAppRegistration()` | POST | `/api/v1/servers/{serverSlug}/plugin-connections/app-registrations` | — | JSON 对象（调用方传入） |
| `submitPublishRequest()` | POST | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/publish-request` | — | {..., ...} |
| `testPluginConnection()` | POST | `/api/v1/servers/{serverSlug}/marketplace/plugin-connection-test` | — | JSON 对象（调用方传入） |
| `testSsoConfig()` | POST | `/api/v1/servers/{serverSlug}/sso-config/{param2}/` | — | — |
| `unpublishCustomPlugin()` | DELETE | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}/publish` | — | {disconnectConnections} |
| `updateCustomPlugin()` | PATCH | `/api/v1/servers/{serverSlug}/marketplace/custom-plugins/{param2}` | — | JSON 对象（调用方传入） |
| `updatePluginConnectionScope()` | PATCH | `/api/v1/servers/{serverSlug}/plugin-connections/{connectionId}` | — | JSON 对象（调用方传入） |
| `updatePluginConnectionSettings()` | PATCH | `/api/v1/servers/{serverSlug}/plugin-connections/{connectionId}` | — | JSON 对象（调用方传入） |
| `usePlatformLoginOptions()` | GET | `/api/auth/platform/login-options` | — | — |
| `useRegistrationAttributionStarter()` | POST | `/api/auth/registration-session` | — | {utmSource, utmMedium, utmCampaign, utmContent, landingPathname, referrer} |
| `verifyAppRegistration()` | POST | `/api/v1/servers/{serverSlug}/plugin-connections/app-registrations/{param2}/verify` | — | — |
| `verifyPluginConnection()` | POST | `/api/v1/servers/{serverSlug}/plugin-connections/verify` | — | JSON 对象（调用方传入） |
| `webhookPathSecretIngressUrl()` | GET | `/api/hooks/{param1}` | — | — |

## 四、认证 / 账号 / MFA / 推送相关接口（网页端 chunk 中出现的路径）

- `/api/auth/google/mobile/handoff`
- `/api/auth/google/mobile/start`
- `/api/auth/oauth2/authorize`
- `/api/auth/oauth2/consent`
- `/api/auth/oauth2/continue`
- `/api/auth/oauth2/public-client`
- `/api/auth/organization-login/recovery`
- `/api/auth/phone-login${e}`
- `/api/auth/platform/login-options`
- `/api/auth/registration-session`
- `/api/auth/sign-up/email/availability`
- `/api/auth/sso/${e}/callback`
- `/api/auth/sso/${e}/start`
- `/api/auth/sso/${n}/start`
- `/api/auth/sso/${r}/start`
- `/api/auth/sso/${t}/callback`
- `/api/auth/sso/${t}/start`
- `/api/auth/sso/bindings`
- `/api/auth/sso/bindings/unlink`
- `/api/auth/sso/cas/app-token`
- `/api/auth/sso/completion`
- `/api/auth/sso/completion/complete-authenticated`
- `/api/auth/sso/completion/complete-otp`
- `/api/auth/sso/completion/send-otp`
- `/api/auth/sso/feishu/mobile/start`
- `/api/auth/sso/feishu/start`
- `/api/auth/sso/login-options`
- `/api/auth/sso/mobile/handoff`
- `/api/v1/account/mfa/passkeys/${encodeURIComponent`
- `/api/v1/account/mfa/passkeys/register/options`
- `/api/v1/account/mfa/passkeys/register/verify`
- `/api/v1/account/mfa/passkeys/verify`
- `/api/v1/account/mfa/passkeys/verify/options`
- `/api/v1/account/mfa/status`
- `/api/v1/account/mfa/totp`
- `/api/v1/account/mfa/totp/confirm`
- `/api/v1/account/mfa/totp/enroll`
- `/api/v1/account/mfa/totp/verify`
- `/api/v1/contact-links/${encodeURIComponent`
- `/api/v1/devices/setup/${encodeURIComponent`
- `/api/v1/invites/${encodeURIComponent`
- `/api/v1/mobile/push/installations`
- `/api/v1/mobile/releases/current`
- `/api/v1/onboarding/invites`
- `/api/v1/onboarding/invites/${encodeURIComponent`
- `/api/v1/users/me/avatar`
- `/api/v1/users/me/channels/${encodeURIComponent`
- `/api/v1/users/me/connected-apps`
- `/api/v1/users/me/contact-requests/${encodeURIComponent`
- `/api/v1/users/me/devices/current`
- `/api/v1/users/me/login-alerts/${encodeURIComponent`
- `/api/v1/users/me/open-app-selection`
- `/api/v1/users/me/self-identity-contacts`
- `/api/v1/users/me/stickers`

说明：better-auth 的邮箱注册/登录常用字段为 `email`、`password`、`name`；MFA、passkey、手机验证码等流程字段可在 `syfo-api-client-extracted.txt` 或对应 chunk 中查看。

## 五、桌面端独有接口如何补参数

Flutter AOT 二进制里的 `syfo_client` 包源码没有保留成可读源码，只保留了字符串常量、模型类名和 `fromJson` 名称，因此后台管理（`/api/v1/admin/*`）和少量桌面端专用接口无法像上面的 JS 模块一样直接读出完整 body。已确认的信息有两类：

- 路径和 HTTP 方法：见 `syfo-app-api-endpoints.md`（含 205 条生产环境确认的路由和 method）。
- 模型类名：二进制中可找到 `Syfo*` 模型（如 `SyfoTask`、`SyfoChannel`、`SyfoAgent`、`SyfoApproval`、`SyfoArtifact`、`SyfoMachine`、`SyfoAdminAgent` 等 130 个 `fromJson` 模型），其 JSON 字段名也以字符串形式存在二进制中，但无法仅靠字符串把字段对应回具体接口。

如果要把后台管理接口的参数也补全，最直接的办法是对运行中的桌面端抓一次真实请求（或拿到 `syfo_client` 的源码），否则只能按上述 JS 客户端同款结构 + 服务端报错逐项推断。

