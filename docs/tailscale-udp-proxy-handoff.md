# Tailscale UDP 代理开发交接

## 目标

让 sing-box 内置的 Tailscale endpoint 能把外层组网 UDP 交给指定的 sing-box outbound。ROG 和 Android 客户端应继续使用原有 tailnet 身份、MagicDNS、访问策略和 Taildrop。yt-ix 可以继续运行原生 `tailscaled`。首轮以 ROG 到 yt-ix 为验收拓扑，保留 DERP 兜底。

## 已知现象

- ROG 配置了 `detour: "proxy"`，但 `sing-box api tailscale ping yt-ix` 显示 `via 149.104.23.221:41641`，yt-ix 也曾记录 ROG 的家宽公网地址。最近一组直连 RTT 为 223–285ms。
- yt-ix 上的 region 900 使用 TCP 20952 提供 DERP、UDP 20952 提供 STUN。IPv4 握手和探测已验证。临时阻断两端直连后，`via DERP(yt-ix)` 收到 12 个回复，其中 8 个为 478–586ms，其余为 1.01–3.22s，另有首次超时。试验未独立确认 DERP TCP 的实际出口，临时防火墙已清理。
- 用户观察到通过代理访问 yt-ix 的公网服务约 20ms。该数值仅用来选择候选出口。UDP 转发及隧道 RTT 需要重新实测。
- `100.80.197.84` 是 yt-ix 的 tailnet IP。应用流量需由 `Tailscale` endpoint 处理，外层 UDP 目标则是协商出来的公网或局域网 IP:port。修改前者的路由无法改变 magicsock 的拨号方式。

## 代码入口

- `option/tailscale.go` 定义 endpoint 配置。`protocol/tailscale/endpoint.go` 将现有拨号选项交给 `tsnet.Server.Dialer`，同时在 `Endpoint.start` 单独设置 `ControlFunc` 和 `ListenPacketFunc`。
- `protocol/tailscale/system_binding.go` 提供系统绑定，Linux `auto_redirect` 下通过 output mark 避免流量回到 TUN。保留它作为默认路径。
- `go.mod` 固定了 `github.com/sagernet/tailscale`。以锁定版本为准检查 `tsnet.Server.ListenPacketFunc`、`netmon.Hooks.ListenPacket` 和 `wgengine/magicsock` 的 bind、收发和 rebind。先验证钩子覆盖的数据路径，并枚举其余调用方，避免无意改写其他 UDP socket。
- `transport/wireguard/client_bind.go` 可参考 sing-box 如何向 outbound 请求 UDP，但 magicsock 要和多个动态地址通信，不能直接照搬单 peer 的 connected UDP bind。

## 实现建议

1. 新增显式的 `udp_detour` 字段（命名待评审），用来指定外层 UDP 的 outbound tag。缺省沿用当前系统绑定，现有 `detour` 行为保持兼容。启动时校验引用和可确定的循环依赖，连同未知 tag 或仅支持 TCP 的出站给出可诊断错误。运行时反复失败应限速记录，避免每个包都刷日志。
2. 优先在 sing-box 侧接入现有监听钩子。先写小型验证，检查代理返回的 packet transport 能否从同一逻辑绑定向多个目的地 `WriteTo`，并按实际远端地址 `ReadFrom`。如果候选 outbound 只支持固定目标的 UDP 会话，就明确限制首版支持范围。按目标拆成多个会话可能改变公网源端口，应先验证 STUN 发现的地址与对端回包能否共用映射。若现有钩子无法区分 magicsock socket，或依赖内部需要真实 UDP socket，再在 fork 中增加范围明确的注入点。
3. 让经代理的 IPv4 magicsock 路径一致承载 WireGuard、disco 和该绑定上的 STUN。核对 `LocalAddr`、源地址返回、读写 deadline、关闭解除阻塞和重绑语义。不要把代理会话的本地地址当作可向 peer 广播的公网地址。检查 batch 和平台专用 socket 优化，代理绑定不能使用时走普通逐包路径。
4. 首版建议只支持 IPv4。启用功能后，外层 UDP 代理失败时由 Tailscale 选择 DERP 兜底，不能静默改走系统 UDP。显式检查 IPv6、旧绑定、缓存候选和 UDP peer relay 是否可能成为旁路。早期可先限制到一个固定、支持 UDP 的代理节点，再实现 selector 切换和重连。重绑与关闭时回收旧会话、接收协程和定时器。拒绝依赖当前 Tailscale endpoint 才能到达的代理出口。
5. 日志或诊断状态区分 `system UDP`、`proxy UDP` 和 `DERP`，带 endpoint、出站 tag、地址族及回退原因。`tailscale ping` 的 `via IP:port` 只表示它选了 UDP 端点，不能独立证明底层是否经过代理。用服务器看到的源地址和客户端出口日志交叉验证。

## 验收

- **Linux 基线**：同一时间段记录公网 UDP 和自建 DERP 的样本，再固定代理节点测试代理 UDP。记录首次连通时间、超时或丢包、RTT 中位数和 P95。报告实测收益，别把已有的约 20ms 当作承诺。
- **路径证据**：ROG 到 yt-ix 测试期间，在 yt-ix 观察 UDP 41641 的源地址，确认来自选定代理出口。同时在 ROG 物理接口验证没有向 yt-ix 公网端点发出直连 UDP。用同一个 tailnet IP 验证 SSH 和 Taildrop，上传后校验文件散列。
- **回归**：验证未配置 `udp_detour` 时保持原有行为。覆盖多个 peer、代理断连和更换出口、网卡切换、重启、UDP 不可用时的 DERP 回退，以及 IPv6 不会意外走系统路径。验证 Linux `auto_redirect` 与 Android VPN socket protection，真机测试 Wi-Fi 和蜂窝切换。
- **交付**：提交 endpoint 配置和文档、必要的适配器或依赖补丁、覆盖多目标收发和关闭重绑的测试，以及两端路径取证和 RTT 样本。首个里程碑是 ROG 到 yt-ix 的可重复验证，通过后再在 Android 推广。
