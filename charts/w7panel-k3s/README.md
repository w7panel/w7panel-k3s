# w7panel-k3s Chart

在支持 Sysrunc OCI adapter、admission 和持久 rootfs 的外层集群中部署 K3s。外层 Pod 使用 `hostUsers:false`，默认 RuntimeClass 留空；需要时指定已有 RuntimeClass。K3s rootfs 默认请求 20Gi PVC，StorageClass 留空使用集群默认值，也可提供 existingClaim。Pod/Service CIDR 必须与外层不冲突。

Chart 默认设置 `systemContainer.enabled=true`，为外层 K3s 添加统一 `sysrunc.io/fs=true` 注解；adapter 参考 Sysbox 配置系统容器权限，FS 不强制 hostUsers:false；此 Chart 的外层 K3s 仍显式使用 hostUsers:false。外层启用 `admission.systemContainer.requireRBAC=true` 时，部署前为提交者和实际创建子资源的受信控制器配置[命名空间 RBAC 授权](https://github.com/w7panel/sysrunc/blob/experiment/runtime-agnostic-fs/skills/sysrunc-runtime-validation/references/system-container-security.md)。旧的隐式放权启动结果不能作为当前版本验收依据。

外层 `systemContainer.seccompScenario` 可留空，或设为 `normal`、`sysinfo-only`；当前 Sysrunc 只通知 `sysinfo`，旧值 `mount-sysinfo` 和 `nested` 会被拒绝。Chart 已为 cert-manager CSI 声明 `/tmp/cert-manager-csi-driver` 的持久 special mount，避免 CSI 双向挂载因父挂载非 shared 而失败。验收应检查内层 CSI `3/3` 并实际挂载证书卷。

## 安装

Chart 默认配置公开镜像 mirror，供内层 K3s 首次拉取 pause 和基础组件镜像；可用 `registries` 覆盖。私有仓库认证、StorageClass、目标节点和其他现场配置放在仓库外的 values 中。不要将 kubeconfig、token 或现场 values 提交到仓库。

```sh
helm upgrade --install w7panel-k3s charts/w7panel-k3s \
  --kubeconfig "$KUBECONFIG" -n "$NAMESPACE" \
  -f /path/to/local-values.yaml --wait --timeout 15m
```

默认使用内层 `overlayfs` snapshotter；containerd 数据目录位于持久 PVC，并已在该文件系统上验证 overlay 挂载；K3s API 就绪检查使用 6443 TCP 端口，与 Sysrunc 验收模板一致。默认通过内层 Helm controller 安装 w7panel-offline，并附带 cert-manager 和 Higress 清单；可分别关闭。启用 cert-manager 时，引导脚本先安装它，等待 Certificate CRD 和 webhook Service endpoint 就绪后，再安装面板，避免面板的证书资源因竞态失败。面板 Chart 默认不创建 `webhook-ca-issuer`，由其升级 Job 安装 CA Issuer，避免与该 Job 的配置冲突。若关闭 cert-manager，部署者须事先提供兼容的 CRD 与 webhook，或自行关闭面板对证书的依赖。内层 Sysrunc 默认关闭，启用 `innerSysrunc.enabled` 后应显式指定与待测代码匹配的 installer 镜像。内层应用安装状态以 HelmChart Job 和目标工作负载为准。

## 独立面板登录与 Ingress 同步

独立管理的 K3s 使用完整 `w7panel-offline`，`childPanel.enabled=false`。默认 `register.needInitUser=true`，首次访问后由部署者创建本地管理员；后续使用本地账号密码登录。它不依赖 CKM 的用户同步或 OIDC。此模式只描述部署方式，不改变面板对内层集群的权限边界。

外部访问时可配置宿主集群的面板 Ingress。只使用 HTTP 时可省略 `tlsSecretName`：

```yaml
panelIngress:
  host: panel.team.example.com
  ingressClassName: higress
  tlsSecretName: panel-tls
```

Chart 在 Helm release namespace 创建面板 Ingress，后端为本 Chart Service 的 `panel:9090`；内层 `w7panel-offline-lb` 将 9090 转发到面板。`panelIngress.tlsSecretName` 引用宿主 release namespace 的证书 Secret。需配置域名 DNS 指向宿主 Ingress 控制器。`ingressSync` 是独立功能：启用后监听内层其他 Ingress，并在宿主 release namespace 生成 HTTPRoute/TLSRoute，路由指向本 Chart Service 的 80/443；内层面板 Ingress 不再由 `panelIngress` 生成。`ingressSync.allowedHostSuffixes` 可选，默认空列表允许所有有效的非空 host。升级时启动脚本只清理带有 `panel-ingress` AddOn 所有者注解的旧内层面板 Ingress，避免旧域名路由残留。

同步器只管理绑定本 release Deployment UID 的路由；重启后全量对账，Ingress 删除或域名移出允许后缀时清理对应路由。若外层已有其他所有者的相同域名路由，同步器记录冲突且不接管。升级前确认 Gateway 允许此 namespace 附着 `http` listener，并已提供 Gateway API v1 HTTPRoute/TLSRoute；使用 TLS 时还需要 `tls` listener。同步器镜像由 `ingress-sync/Makefile` 构建；启用时必须使用已推送的镜像 tag。内层 Higress 使用 K3s ServiceLB 在节点网络命名空间监听 80/443；实际验收仍需检查 ServiceLB Pod、Gateway 路由状态及对应的 HTTP 或 HTTPS 请求。

启用 `innerSysrunc.enabled` 后，内层自动使用仅 FUSE 的 `/proc`、`/sys` 视图模式；应用仍通过 `sysrunc.io/fs=true` 开启视图隔离。内层不创建 seccomp listener 或 FD broker，不自动增加系统容器权限，pause 容器不创建 FUSE 会话。用户配置的普通 seccomp、AppArmor 和 capabilities 保留；内层无法撤销内核已继承的外层过滤器。

Higress 的 LoadBalancer class 依赖对应控制器；外层 Service 默认 ClusterIP。K3s API 端口及面板相关端口的 Service 声明不代表内层应用已经监听。外层 Pod Ready 只能证明 K3s API 就绪，需另查内层 Helm release、安装 Job、admission、agent、CSI 和应用状态。

## 持久化与升级

Chart 目录和名称为 `w7panel-k3s`。默认资源名仍为 `<release>-k3s`；上面的 `w7panel-k3s` release 会创建 `w7panel-k3s-k3s` Deployment、Service 和 PVC，以及 `w7panel-k3s-k3s-token` Secret。`fullnameOverride` 可指定完整资源名。

从旧 `sysrunc-k3s` Chart 升级时，保留原 release 名、namespace 和已有 values，并补充以下配置；`fullnameOverride` 填入实际旧资源名，保留原 `persistence.subPath`，`selectorNameOverride` 保留 Deployment 的不可变 selector。不要为改 Chart 名创建新 release 来接管原 PVC。

```yaml
fullnameOverride: sysrunc-check-k3s # 示例：替换为实际旧资源名
selectorNameOverride: sysrunc-k3s
```

PVC 和 token Secret 默认保留，升级复用同一资源。复用 existingClaim 时必须保持 rootfs subPath。只重建 Pod 验证标记，不删除 PVC。

不要使用直接 set image 与 Helm 混合管理同一字段。应用控制器或面板的安全配置应在对应组件中处理，不能将临时现场修改作为本 Chart 已支持的功能。

## 打包与验证

`./package.sh` 使用仓库内的 `files/sysrunc.tgz` 打包，可独立构建。需要更新内嵌 Sysrunc 子 Chart 时，先取得对应版本的 [Sysrunc Chart](https://github.com/w7panel/sysrunc/tree/experiment/runtime-agnostic-fs/charts/sysrunc)，再设置 `SYSRUNC_CHART_DIR=/path/to/sysrunc/charts/sysrunc ./package.sh`；将更新后的 `files/sysrunc.tgz` 一起提交。离线渲染指定满足最低版本的 `--kube-version 1.35.6`。验收步骤见 [Sysrunc 独立 K3s 验收](https://github.com/w7panel/sysrunc/blob/experiment/runtime-agnostic-fs/skills/sysrunc-runtime-validation/references/standalone-k3s.md)。

## 发布

在仓库根目录配置 Docker 镜像仓库登录，并设置 `ZPK_DOCKER_PASSWORD`（也支持 `ZPK_IDC_PASSWORD` 或 `PASSWORD`）后执行 `make full`。`VERSION` 默认取自 `Chart.yaml`；可通过 `make full VERSION=x.y.z` 指定发布版本，无需修改 `Chart.yaml`。命令依次打包 Helm Chart、构建并推送 `ingress-sync` 镜像，再通过 ZPK v2 CLI 拉取 `w7panel-k3s` 应用、更新 Helm 内容并发布。此命令不部署集群，也不创建 Git tag。

可单独执行 `make build-helm`、`make build-image` 或 `make push-zpk`。Helm 包输出到 `dist/`；打包时将同步器镜像标签设为 `<VERSION>-k3s-ingress-sync`，并用 `VERSION` 设置打包后的 Chart 版本，不会改动源码中的默认 values 和表示 K3s 版本的 `appVersion`。ZPK CLI 默认路径为 `/usr/local/bin/zpk`；缺失时会下载 v2 CLI。可通过 `ZPK_BIN`、`ZPK_DOWNLOAD_URL`、`ZPK_NAME`、`ZPK_HOST` 或 `IMAGE_REPOSITORY` 调整路径、下载地址、应用名、域名和镜像仓库。默认 ZPK 域名为 `zpk.idc.w7.com`。

发布时使用临时配置目录，ZPK 登录信息和拉取的应用包不会写入仓库。
