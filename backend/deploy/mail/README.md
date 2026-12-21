# BillW Mail — 自建邮件可行性调查与部署方案

本目录记录在首尔 VPS 上部署自建邮件服务（BillW Mail）的可行性调查结果、选型结论、待用户完成的 DNS / 服务商操作，以及可执行的部署步骤。调查时间为 2026-12-21，所有网络结论均来自实测。

## 1. 部署前可行性调查（实测）

| 检查项 | 结果 |
|---|---|
| 服务器 | 腾讯云轻量应用服务器 Lighthouse，地域首尔，实例名 `lh-1302879034-lhins-kqpqp6k2`，Debian 12，2 vCPU / 3.7 GB RAM / 59 GB 磁盘（已用 21%，含 2 GB swap） |
| 出站 TCP 25 | **被拦截**：`gmail-smtp-in.l.google.com:25`、`mx.qq.com:25`、`outlook-com.olc.protection.outlook.com:25` 均连接失败 |
| 入站 25 / 465 / 587 / 993 / 143 | 从公网探测全部被拦截（腾讯云 Lighthouse 防火墙 + 本机 ufw；当前公网仅开放 22 / 80 / 443 / 1145） |
| PTR / rDNS | `43.133.245.241` 无 PTR 记录；Lighthouse 实例无法在服务器内自行设置 PTR |
| IP 信誉 | Spamhaus ZEN `241.245.133.43.zen.spamhaus.org` 返回 **127.0.0.11（PBL，Policy Block List）**，说明该地址属于运营商地址段，直接投递会被大量收件服务器降级或拒收 |
| 现有邮件 DNS（billw.top，阿里云 DNS） | 无 MX、无 SPF（TXT）、无 DMARC（`_dmarc`）、无 DKIM 选择器记录；`billw.top` A → Vercel，`api`/`insights` A → VPS |
| 本机现有邮件相关服务 | Debian 默认 `sendmail.service`（仅监听 `127.0.0.1:25` / `587`）与 `mta-sts-daemon`（`127.0.0.1:8461`），未改动 |
| 资源占用 | 内存已用约 1.3 GB / 3.7 GB；现有 billw-insights 限制 192 MB；未安装 Docker |

### 结论（如实汇报，不绕过限制）

1. **腾讯云默认封禁出站 TCP 25**，且入站 25 同样不可达；在没有服务商解封前，任何自建 MTA 都**无法**直接向 Gmail / Outlook / QQ 等外部 MX 投递，也无法接收外部来信。
2. 公网 IP 被 **Spamhaus PBL** 收录且没有 PTR。即使解封 25 端口，也需要向腾讯云申请设置 PTR（`mail.billw.top`）并向 Spamhaus 申请移除 PBL，否则外部投递成功率极低。
3. 因此本阶段**不部署**外部可达的邮件服务器，不修改防火墙开放 25/465/587/993，不搭建无法工作的入口，也不伪造发送成功。

## 2. 开源邮件服务器选型评估

| 方案 | 结论 | 说明 |
|---|---|---|
| **Stalwart Mail Server v1.3.2**（Rust，AGPL-3.0） | **首选（待基础条件满足后部署）** | 单一二进制，原生支持 SMTP Submission 465/587、IMAP 993、JMAP（BillW Mail 模块已按 JMAP RFC 8620/8621 实现）、DKIM/SPF/DMARC、反垃圾、自动 DKIM 轮换；配置存于内嵌 RocksDB/SQLite 并通过 JMAP 管理 API 修改（可用 `stalwart-cli apply` 声明式下发）。注意：v1.3 默认缓存与队列内存上限合计约 2.4 GiB，**部署时必须先通过 `SystemSettings` 降低内存上限并用 systemd `MemoryMax` 兜底** |
| Postfix + Dovecot（Debian 原生包） | 备选 | 极轻量（约 50 MB 内存）、最成熟；但不提供 JMAP，需要把 BillW Mail 模块改写为 IMAP 协议或额外部署 Webmail，维护成本更高 |
| docker-mailserver | 不采用 | 当前 VPS 未安装 Docker，引入容器运行时与镜像体积不划算 |

## 3. 已完成的内部邮件系统（无需等待外部条件）

- Go `internal/mailer`：SQLite 持久化队列、事件幂等（`dedupe_key` + `ON CONFLICT DO NOTHING`）、指数退避重试（1m/5m/30m/2h/8h，最多 5 次）、5xx 永久失败快速终止、退信/投诉屏蔽列表、全局与单邮箱小时/日限流、点赞通知 6 小时冷却与取消点赞撤回、退订即时取消队列。
- 模板中心：9 类系统模板（中英文共 18 份），数据库可编辑、复制、删除个人模板、恢复系统默认、版本记录、变量实时预览（`html/template` 自动转义，无代码执行）、测试发送。
- 品牌邮件模板：复用 billw.top 配色（`#fbfaf8` / `#f3f1ed` / `#292b27` / `#66705b`）、`billw.` 文字 Logo 与 favicon 风格徽标、Georgia/system-ui 回退字体、表格布局与内联样式；无远程图片、无跟踪像素；每类提供 HTML + 纯文本；可选通知带 `List-Unsubscribe` 与 `List-Unsubscribe-Post: List-Unsubscribe=One-Click`。
- 退订页面：GET 仅展示确认/偏好表单（防止邮件安全扫描器误触发），POST 执行退订或保存偏好；支持一键退订与偏好管理，不要求登录。
- BillW Mail 模块：已实现 JMAP 客户端（邮箱文件夹、邮件列表/搜索、阅读、发信、回复/全部回复/转发、草稿保存/更新、移动/垃圾邮件/垃圾箱/永久删除、附件上传下载、身份选择、联系人）与 Insights UI；未配置凭据时如实显示"尚未配置"。
- 本地端到端验证：Go 测试通过内置假 SMTP 服务器验证真实 SMTP 投递、重试、永久失败、退信解析；浏览器端到端验证验证邮件经队列投递至本地 SMTP sink 并可完成完整流程。

## 4. 恢复外部邮件前必须完成的事项（需要您操作 / 确认）

1. **腾讯云控制台**：
   - 申请解封 **出站 TCP 25**（工单/控制台"25 端口解封"）；同时确认入站 25 未被安全组拦截。
   - 在 Lighthouse 防火墙放行入站 `25`、`465`、`587`、`993`（以及可选 `143`/`995`/`4190`；不需要对公网开放 `8080`）。
   - 提交 **反向 DNS（PTR）** 申请：`43.133.245.241` → `mail.billw.top`。
2. **阿里云 DNS（billw.top）** 添加以下记录（现有 MX/SPF/DKIM/DMARC 均为空，不会覆盖现有记录）：

   | 类型 | 主机记录 | 记录值 | 说明 |
   |---|---|---|---|
   | A | `mail` | `43.133.245.241` | 邮件服务器主机名 |
   | MX | `@` | `mail.billw.top`（优先级 10） | 接收 `@billw.top` 邮件 |
   | TXT | `@` | `v=spf1 mx -all` | SPF（仅允许 MX 主机发信） |
   | TXT | `_dmarc` | `v=DMARC1; p=quarantine; adkim=s; aspf=s; rua=mailto:postmaster@billw.top; pct=100` | DMARC |
   | TXT | `<selector>._domainkey` | 部署 Stalwart 后由系统生成并填入 | DKIM（selector 以 Stalwart 配置为准，例如 `stalwart._domainkey`） |
   | A（可选） | `autoconfig`、`autodiscover`、`mta-sts`、`ua-auto-config` | `43.133.245.241` | 仅当启用 Stalwart 自动 ACME 证书时需要，证书会覆盖这些名字 |
   | CNAME（可选） | `mta-sts` 策略文件 | 由 Nginx 静态提供 `/.well-known/mta-sts.txt` | 可后续启用 |

3. **Spamhaus PBL 移除**：向腾讯云提交 PBL delisting 请求（或由腾讯云向 Spamhaus 申请），否则 Gmail/Outlook 仍可能拒收或标记垃圾邮件。
4. 声明：**不购买任何第三方邮件服务**；上述解封与 PTR 均为腾讯云免费工单流程，但需要您本人在云控制台/工单提交。

## 5. 条件满足后的部署步骤（VPS，root 执行）

> 所有步骤在 `mail.billw.top` 解析生效、25 端口解封、确认云防火墙放行后进行；不与现有 sendmail（仅 127.0.0.1）冲突，Stalwart 监听公网 IP 与 `127.0.0.1:10025` 内部注入端口。

```bash
# 1) 安装 Stalwart v1.3.2（官方脚本，会创建 stalwart 系统用户与 systemd 服务）
curl --proto '=https' --tlsv1.2 -sSf https://get.stalw.art/install.sh -o /tmp/stalwart-install.sh
sh /tmp/stalwart-install.sh

# 2) 通过 SSH 隧道访问 setup wizard（8080 不对公网开放）
#    本地执行: ssh -L 8080:127.0.0.1:8080 root@43.133.245.241
#    然后浏览器打开 http://127.0.0.1:8080/admin
#    - 临时管理员密码: journalctl -u stalwart -n 200 | grep -A8 'bootstrap mode'
#    - 向导填写: Server Hostname = mail.billw.top, Default Domain = billw.top
#    - TLS: 暂不勾选自动 ACME（先以自签/手动证书或等 DNS 全部生效后再开启）
#    - 存储: RocksDB（默认 /var/lib/stalwart/）
#    - 目录: Internal；完成后创建账户（见第 3 步）
#    - 生成 DKIM 密钥后，把 DNS 记录页面给出的 TXT 值添加到阿里云 DNS

# 3) 创建账户（WebUI 或 stalwart-cli），密码使用随机强密码并只保存在 /etc/billw-insights/env：
#    me@billw.top            （个人邮箱，显示名 BillW Gong）
#    hello@billw.top         （hello 作为 me 的别名或独立轻量账户）
#    notifications@billw.top （自动通知专用；仅授予 SMTP 发信与自身邮箱权限）
#    postmaster@billw.top
#    abuse@billw.top

# 4) 配置监听器（WebUI → NetworkListener 或 stalwart-cli）：
#    - smtp      : <公网IP>:25    （仅接收 billw.top 本地域邮件；关闭 Open Relay）
#    - submission: <公网IP>:465   （隐式 TLS，需认证）与 <公网IP>:587（STARTTLS，需认证）
#    - imap      : <公网IP>:993   （隐式 TLS）
#    - internal  : 127.0.0.1:10025（仅本机、仅允许 notifications@billw.top 发件，供 Go 队列注入）
#    - jmap/http : 127.0.0.1:8080（仅本机，供 BillW Insights 代理；严禁对公网开放）
#    禁止监听明文 0.0.0.0:25 以外的未认证转发；SystemSettings 中降低缓存/队列内存上限（目标 < 600 MB），
#    并在 /etc/systemd/system/stalwart.service.d/limits.conf 里设置 MemoryMax=768M。

# 5) 接入 BillW Insights（/etc/billw-insights/env，root:billw 640）：
#    INSIGHTS_SMTP_ADDR=127.0.0.1:10025
#    INSIGHTS_SMTP_TLS=none
#    INSIGHTS_MAIL_WORKER=1
#    INSIGHTS_JMAP_URL=http://127.0.0.1:8080/jmap/
#    INSIGHTS_JMAP_USER=me@billw.top
#    INSIGHTS_JMAP_PASSWORD=<me@ 的强密码>
#    INSIGHTS_JMAP_NOTIFY_USER=notifications@billw.top
#    INSIGHTS_JMAP_NOTIFY_PASSWORD=<notifications@ 的强密码>
#    systemctl restart billw-insights && systemctl restart stalwart

# 6) 防火墙（仅 ufw；若 Lighthouse 防火墙已在控制台放行则同步确认）
ufw allow 25/tcp
ufw allow 465/tcp
ufw allow 587/tcp
ufw allow 993/tcp

# 7) 备份 /etc/stalwart（含 config.json）与 /var/lib/stalwart（RocksDB），纳入每日备份与磁盘配额监控
```

### 验收清单（按您的要求逐项实测，不以 SMTP 250 代替收件箱验证）

- 内部收发：`notifications@` → `me@`、`me@` → `notifications@`（IMAP/JMAP 读取）。
- 外部收信：Gmail / Outlook / QQ 邮箱发信至 `me@billw.top`，在 Insights → BillW Mail 中可见。
- 外部投递：向 Gmail / Outlook / QQ 邮箱发送真实邮件并确认进入收件箱（非仅 SPF/DKIM 通过）。
- SPF / DKIM / DMARC：用 `dig` 与收件箱"显示原始邮件"核对三者为 pass。
- 凭据隔离：用 `notifications@` 凭据尝试登录 `me@` 邮箱必须失败；反之邮件发送额度独立。
- 资源占用：`systemctl status stalwart` 与 `ps_mem` 记录内存/CPU；确认不影响 DSH Insights / LMWiki / MySQL / billw-insights。
- 备份恢复：导出/恢复测试，确认账号、邮件、模板与队列均可恢复。
