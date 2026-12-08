# Anpin 定制版发布与部署

本仓库基线：官方 v0.2.27 + Anpin 会员、支付核验、错误脱敏和历史迁移兼容。不要点击应用内指向官方仓库的更新按钮：它不保留定制代码。

## 流程

1. `Anpin Merge Upstream` 输入官方标签，创建合并 PR；冲突时失败关闭，人工解决，不自动覆盖定制。
2. PR/主分支运行 `Anpin CI`：后端默认+unit、前端完整测试及构建、部署脚本测试。
3. 审阅迁移后，在通过测试的提交创建 `v0.2.27-anpin.1` 格式标签。
4. `Anpin Release` 重跑 CI，构建 GHCR 镜像，运行独立 PG/Redis 的会员/模拟支付回测，通过后 OIDC 签名并创建 Release 清单。
5. 人工运行 `Anpin Deploy Approved Release`，输入 Release 标签。
6. 新服务器专用 `anpin-staging` runner 验签、复跑独立测试并清理。
7. GitHub `production` Environment 的 Required reviewers 人工批准后，调用已预装的生产部署控制器。
8. 控制器校验签名、镜像 SHA、备份凭据及兼容确认，启动另一槽，检查健康后 Nginx reload；失败恢复旧上游。旧容器保留，已有连接不会被主动停止。

镜像在测试前以候选标签推送，但只有测试通过后才签名、生成 Release。部署必须用摘要和签名，不能用 `latest`。

## 必需 GitHub 设置（仅提交代码不会自动创建这些设置）

- 仓库建议设为 Private；保护 main：禁止强推，必须 PR + required checks（CI backend/frontend/delivery）。
- Settings → Actions → General：允许 Actions 创建 PR；GHCR 包绑定本仓库并允许 GITHUB_TOKEN 写包。
- Settings → Environments：创建 staging 和 production，只允许 main 部署。
- production 必须设置 Required reviewers，并关闭管理员绕过（若套餐支持）。**没有审批规则，`environment: production` 本身不会自动要求审批。** 不支持私有仓库审批的套餐请升级套餐或保留外部发布审批，不得称为已有人审门禁。
- production 环境 Secrets：DEPLOY_HOST、DEPLOY_PORT、DEPLOY_USER、DEPLOY_SSH_KEY、DEPLOY_KNOWN_HOSTS。
- SSH 主机公钥须通过现有可信连接核验，不用临时 ssh-keyscan 自动信任。
- Settings → Actions → Runners：在新服务器注册专用 runner，标签 anpin-staging。所需 Docker、Python3、gh、bash；cosign 由 workflow 安装。runner 账户能访问 Docker 即拥有高权限，应仅限受信任 main 工作流，禁止 PR 使用它。更强隔离建议在独立 VM 上运行，不与生产密钥共用宿主机。
- GitHub 环境审批、runner 注册、Secrets 需要管理员授权；Deploy Key 只能推送代码，不能配置这些设置。
- 工作流使用官方 Actions 版本标签。高保证环境建议再固定审核过的提交 SHA 并使用 Dependabot 更新。

## 合并下一官方版

Actions → Anpin Merge Upstream → 输入 `v0.2.28`。
GITHUB_TOKEN 创建的 PR 不会保证触发后续 CI。可由管理员关闭再重新打开 PR 触发，或改用权限受限的 GitHub App token；必须确认 required checks 已实际通过。

手动等效步骤：

```bash
git remote add upstream https://github.com/Wei-Shaw/sub2api.git
git fetch upstream tag v0.2.28
git switch -c anpin/upstream-v0.2.28 main
git merge --no-ff v0.2.28
# 解决冲突；核对会员/支付/脱敏测试和新增 SQL；提交 PR
```

不要修改已有迁移文件/历史校验值来绕过校验。新增变更使用新迁移。发布标签须与 backend/cmd/server/VERSION 官方基线一致。

## 首次生产接入（必须单独安排，不由首次 push 自动执行）

当前线上是 Nginx 固定指向 8080；控制器不能直接套用，必须先完成双槽接入和旧/新版本共存验证。控制器仅管理同一宿主机的 blue/green 槽，不是跨服务器权重负载均衡器。跨服务器入口切流需要另行配置，不能声称这份模板已改变主站流量。

1. 在部署目标安装 Docker、Nginx、Python3、经官方来源验证的 cosign（/usr/local/bin/cosign）。私有 GHCR 在目标机使用 read:packages 凭据登录，不使用仓库写 Token。
2. 以 root 安装 controller.py 为 /usr/local/sbin/anpin-deploy（0755、root 属主），配置文件放 /etc/anpin-deploy/config.json（0600）。目录和父目录不得由部署用户写入。
3. 从 config.example.json 创建配置，默认 production_enabled=false；应用配置须显式 server.host=0.0.0.0、server.port=8080、AUTO_SETUP=false，数据库和 Redis 使用生产私网地址。容器中的 127.0.0.1 不是宿主 SSH 隧道；不能原样复制之前待命配置。不要将数据库端口暴露公网。
4. 建立配置指定 Docker 网络和已运行的 blue 旧版本。两个槽只监听宿主 127.0.0.1:18081/18082。
5. Nginx `upstream anpin_app { include /etc/nginx/anpin-active.inc; }`；include 初始内容严格为 `server 127.0.0.1:18081;` 加换行。业务代理改指 `http://anpin_app`，保留原路由、支付路由、TLS、流式响应超时、proxy_buffering off。nginx -t 通过后平滑 reload；首次改造不在自动脚本范围。
6. 备份系统完成实际备份和隔离恢复验证后，生成 root 只读凭据：

```json
{"database_scope":"production-sub2api","backup_id":"实际备份标识","sha256":"实际备份文件SHA256","completed_at":1790000000,"restore_verified":true}
```

凭据是对现有备份系统的信任接口，不是脚本自行验证所有备份内容；严禁编造或更新时间冒充已备份。默认要求 6 小时内并与目标库匹配。

7. 确认新旧应用对迁移后 schema 兼容、后台任务互斥、账户刷新、并发额度与 SSE 行为；再设置 mixed_version_compatibility_verified=true、production_enabled=true。
8. 创建专用 SSH 部署用户，只授予固定 `/usr/local/sbin/anpin-deploy` 的 sudo 权限；禁止写控制器、配置、PATH 目录或 Docker socket。SSH key 加 restrict，主机公钥存入 Environment Secret。控制器严格校验所有输入。

## 回退边界

- 候选不健康：不切流量，停止候选。
- 切换或公共健康检查失败：恢复原 upstream 并 reload，再停止候选。
- 如果恢复本身失败：报错并保留容器供人工恢复，不宣称已回退成功。
- 仅处理本次同步部署窗口；不提供持续故障监控。旧应用保留以便连接自然结束；下一次复用旧槽前确认流式请求已排空。
- **应用回退不恢复数据库，不撤销迁移。** 若迁移不向后兼容，必须另用维护窗口/分阶段迁移，不能依赖蓝绿回退。
- 健康端点通过不等于业务全部通过；首次生产发布还要真实 API/支付观察和容量检查。

## 验证命令

```bash
python3 -m unittest discover -s deploy/anpin/tests -v
bash -n deploy/anpin/ssh-deploy.sh
ANPIN_TEST_IMAGE=sub2api:0.2.27-anpin.1 python3 deploy/anpin/tests/sidecar_v0217.py run empty
python3 deploy/anpin/tests/empty_business_v0217.py
python3 deploy/anpin/tests/empty_payment_e2e_v0217.py
python3 deploy/anpin/tests/sidecar_v0217.py cleanup empty
```

测试只创建固定前缀 anpin-delivery-ci 的独立容器和 internal 网络，不读取生产配置。合成数据回测不能替代生产全量副本迁移演练。


## Website updates (isolated preview only)
The version menu reads validated releases from peterandhelen/anpin. When ANPIN_UPDATE_SOCKET is configured, it requests the host preview_updater.py over a Unix socket. The host verifies the signed digest, snapshots the isolated test database, starts a candidate, checks health, then switches the Nginx preview upstream. The UI polls task status and reloads after success. Container mode blocks in-place binary replacement and manual restart.
The broker only permits the isolated test Docker network and fixed fixture data path. It is not a production deployment broker. Install cosign on the host; GHCR must be public or the host must have a read-only package credential. Private GitHub API access is not configured. The website does not mount the Docker socket.
The admin update button executes the isolated preview deployment immediately and does not use the GitHub production approval environment. Production deployments continue through the separate approved workflow. The current preview uses HTTP; do not store production credentials there.
