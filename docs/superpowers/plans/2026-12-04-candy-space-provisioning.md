# WeKnora 孩子空间自动开通实施计划

> 实施时按任务使用 superpowers:executing-plans 或 superpowers:subagent-driven-development。当前仅供评审。

**目标** 为 Candy 提供可重试的工作空间、知识库和受限资料凭证开通接口。

**架构** Go/Gin 与既有数据库迁移机制。新增集成开通记录，按已认证的集成实例和孩子空间 UUID 隔离。复用现有租户、知识库和 API Key 服务的校验及持久化语义。

**设计** 同级 Candy 仓库 `docs/superpowers/specs/2026-12-04-child-spaces-design.md` 定义完整契约。

### W1 建立受限接口与开通记录

文件包括 `internal/router/routes_auth_tenant.go`、新增 `internal/handler/candy_provisioning.go`、`internal/types/candy_provisioning.go`、`internal/application/repository/candy_provisioning.go` 及 `migrations/` 下相应方言迁移。

- [ ] 写 `TestCandyProvisioningAuth` 和 `TestCandyProvisioningUniqueByIntegration`。断言无开通权限返回 401/403、普通资料 Key 被拒绝、两个集成实例使用同一 UUID 时不会取得对方绑定。
- [ ] 运行 `go test ./internal/handler ./internal/application/repository -run 'TestCandyProvisioning'`，确认新行为尚未实现。
- [ ] 增加显式启用的集成路由。实现 `PUT /api/v1/integrations/candy/child-spaces/{child_space_id}` 和该路径下的 `POST /ack` 的请求校验和授权。持久化集成身份、UUID、阶段和远端标识，按集成身份与 UUID 建唯一约束。接入启用部署所支持的数据库方言迁移。
- [ ] 重跑测试，并确认现有租户管理入口和通用资料 Key 权限保持兼容。

### W2 幂等分阶段创建工作空间、知识库和凭证

依赖 W1。新增 `internal/application/service/candy_provisioning.go` 与同名测试。复用 `internal/application/service/tenant.go`、`knowledgebase.go`、`tenant_api_key.go` 的领域校验，按需扩展同事务调用能力。

- [ ] 写 `TestCandyProvisionConcurrentRequests`、`TestCandyProvisionResumesAfterEachStage` 和 `TestCandyProvisionAckReplay`。覆盖并发时每类资源只创建一次，每阶段提交后模拟超时，回执前获得同一凭证，回执后重放返回同一绑定且 api_key 为 null。
- [ ] 执行 `go test ./internal/application/service -run 'TestCandyProvision'`，确认失败。
- [ ] 实现 `Provision(ctx, integrationID, childSpaceID)` 和 `Acknowledge(ctx, integrationID, childSpaceID, credentialID)`。在每个资源事务内写入对应阶段标识，事务外副作用用稳定资源标识续跑。并发进行中可返回 202 和 Retry-After。服务端用受管密钥加密待回执凭证。仅匹配当前凭证 ID 的回执可清除密文，重复回执返回 204。
- [ ] 重跑测试。检查资料 Key 仅能访问绑定知识库及约定的上传、读取解析状态等操作，验证对另一知识库和开通接口均拒绝。

### W3 接口文档、部署与双仓库联调

依赖 W2。更新 `website-docs/04-api/02-api-tenant.md`、Swagger 产物和相关配置示例。

- [ ] 用合成凭证验证集成功能关闭、开通凭证错误、Key 权限错配、并发和断线重试。核对日志和 API 错误无明文 Key。
- [ ] 运行 `go test ./internal/router ./internal/handler ./internal/application/service ./internal/application/repository`、`make docs`、`make docs-check`。在目标数据库演练迁移。
- [ ] 与 Candy C5 联调。对比两个孩子的空间和知识库 ID，验证同一孩子重复开通取得相同 ID，上传文件只在对应知识库出现。注入确认前后的超时，核对两边记录和暂存凭证状态。最后用另一孩子的凭证直接调用资料 API，确认 WeKnora 本身也拒绝跨空间读取。

### 并行与交接

W1–W2 可与 Candy C1、C3、C4 并行。Candy C2 按共享契约接模拟服务，可与 W2 并行。W3 先验证真实服务与数据库迁移，再与 Candy C5 合并联调结果。若需变更字段、状态码或凭证回执语义，两边先同步更新共享设计和契约用例。

### W4 验证复习问答可复用接口

接口走查可与 W1 并行，目标环境验证依赖 W2 签发的知识库限定 Key。检查 `website-docs/04-api/02-api-chunks.md`、`internal/handler/chunk.go`、`internal/types/knowledgebase.go` 和 `miniprogram/pages/chat/`。

- [ ] 验证解析后的资料可用 `GET /api/v1/chunks/{knowledge_id}` 分页读取，确认分块正文、问题文本、版本与可用来源定位的实际返回结构。验证对应知识库启用分块问题生成时的可用性和模型依赖。
- [ ] 用两个测试空间验证本库 Key 可用 retrieve 权限读分块，对另一空间被拒绝。把分块读取权限纳入凭证验收。
- [ ] 向 Candy C6 交付脱敏响应样例与字段映射。优先复用现有接口；若缺定位或问题字段，记录实际缺口并先验证 Candy 端是否可用现有分块内容降级。新 WeKnora API 另行约定必要变更。
- [ ] 运行 `npm --prefix miniprogram test` 核验参考客户端基线。Candy 无需修改 WeKnora 小程序或接入其直连配置。

### 2026-12-05 实施进度

- 已实现开通记录迁移、独立认证路由、三个阶段的事务化创建与回执。资料 Key 数据库行只保存认证哈希，交接密文单独保存。回执后删除交接密文。
- 使用 macOS 15.4 SDK 的定向 Go 检查通过，覆盖相同 UUID 的集成隔离、事务回滚、并发开通、重复确认和权限入口。Candy 侧合成测试已接通持久任务和回执。
- 恢复第一步：在目标实例用合成资料开通两个孩子空间，检查实际解析配置和限定知识库 Key 权限，核对故障恢复。W3 的部署联调与 W4 的资料分块验证仍待完成。
- 相关包全量 Go 测试中 repository、handler、router、container 通过。service 包的既有 `TestSkillPythonVerifier/a_requirement_the_venv_does_not_carry` 失败，预期报错但收到 nil。开通定向用例通过。

### 设计修订：多应用接入

以下修订取代 W1 中一套 Candy 专用环境变量及路由的方案。当前开发实现仍是 Candy 专用版本。

- 通过运维管理入口注册应用和发放凭证。应用保存不可变 ID、显示名称、状态。应用凭证保存可识别编号、认证哈希、有效期和吊销状态。明文仅签发时返回。轮换先签发新凭证，再吊销旧凭证，应用 ID 保持稳定。应用身份取自认证结果。
- 将开通路由改为 `PUT /api/v1/integrations/spaces/{external_space_id}`，回执改为该路径下的 `POST /ack`。现有回执字段和资料 Key 交付机制保持原契约。
- 开通记录按可信应用 ID 和外部空间 UUID 唯一。应用凭证只可调用开通和回执接口，知识库资料 API 仍使用限定到单个知识库的资料 Key。应用停用后拒绝应用凭证，资料 Key 可独立吊销。
- W1 先建应用注册与凭证持久层、管理入口和通用鉴权，W2 再接入现有分阶段开通和回执，Candy C2 同步更新路径。使用两个应用凭证和同一 UUID 验证分别开通、交叉回执被拒、轮换后复用原绑定、旧令牌失效。联调由 Candy 作为首个注册应用。

### W5 应用模型配置与空间初始化

依赖应用注册与凭证管理。控制台「接入应用」增加模型配置，选项复用「模型管理」已配置的模型，按模型类型过滤。应用保存模型引用和启用的能力，服务端按目标空间校验模型可见性、类型和可用状态。模型配置与应用凭证独立，轮换凭证不改变模型绑定。

- [ ] 确认模型管理中的模型在子空间的共享规则。新空间只引用获准共享且在目标空间可解析的模型 ID。需要显式共享授权时，开通阶段通过现有模型授权路径完成，避免复制供应商密钥或引用其他空间的私有模型。
- [ ] 配置知识库加工。Embedding 为必填，摘要和问题生成绑定相应文本模型；启用图片解读或音频转录时分别绑定 VLM 和 ASR。按现有模型字段与管线设置写入知识库。
- [ ] 配置应用的默认智能体。将对话模型、可选 Rerank 和启用的多模态能力绑定到默认智能体，检索范围限制为当前孩子知识库。持久化智能体 ID 与开通进度，重试复用既有配置。
- [ ] 在标记开通成功前校验必要模型已经写入并能在目标空间解析。缺配置时返回明确的可修复状态或错误，Candy 不显示资料空间已就绪。配置补齐后用原空间 UUID 重试。
- [ ] 为已开通且模型缺失的空间提供补配流程，复用现有知识库和资料。配置 Embedding 后重新解析已有失败文件。已有向量索引的空间更换 Embedding 时走显式迁移流程。
- [ ] 验收覆盖缺少 Embedding、私有模型对目标空间不可见、同一开通重试、两个应用不同模型配置、已上传失败资料重新解析，以及默认智能体只检索本孩子的资料。

W5 首批实现采用模型管理中已共享且启用的模型，优先选默认项。知识库写入 Embedding、摘要和可用的视觉、语音模型，并创建单库范围的默认智能体。旧绑定重新调用开通接口时可补空的 Embedding。缺必要模型时返回 integration_models_required。本地 PostgreSQL 已将选定模型设为共享，并完成现有 Candy 空间的显式模型重置。逐应用模型授权与控制台选择仍待完成。

最新模型默认值、高级设置和存量重置验收见[接入应用空间的模型默认值](../specs/2026-12-06-integration-space-model-defaults.md)。
