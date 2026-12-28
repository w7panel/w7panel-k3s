# w7panel-k3s Chart

在支持 Sysrunc OCI adapter、admission 和持久 rootfs 的外层集群中部署 K3s。外层 Pod 使用 `hostUsers:false`，默认 RuntimeClass 留空；需要时指定已有 RuntimeClass。K3s rootfs 默认请求 20Gi PVC，StorageClass 留空使用集群默认值，也可提供 existingClaim。Pod/Service CIDR 必须与外层不冲突。

系统容器支持需显式设置 `systemContainer.enabled=true`，该选项添加统一 `sysrunc.io/fs=true` 注解；adapter 参考 Sysbox 配置系统容器权限，FS 不强制 hostUsers:false；此 Chart 的外层 K3s 仍显式使用 hostUsers:false。外层启用 `admission.systemContainer.requireRBAC=true` 时，部署前为提交者和实际创建子资源的受信控制器配置[命名空间 RBAC 授权](https://github.com/w7panel/sysrunc/blob/experiment/runtime-agnostic-fs/skills/sysrunc-runtime-validation/references/system-container-security.md)。旧的隐式放权启动结果不能作为当前版本验收依据。

## 安装

在仓库外准备 values，设置 StorageClass、镜像 mirror、目标节点和可用镜像。不要将 kubeconfig、token 或现场 values 提交到仓库。

```sh
helm upgrade --install w7panel-k3s charts/w7panel-k3s \
  --kubeconfig "$KUBECONFIG" -n "$NAMESPACE" \
  -f /path/to/local-values.yaml --wait --timeout 15m
```

默认通过内层 Helm controller 安装 w7panel-offline，并附带 cert-manager 和 Higress 清单；可分别关闭。内层 Sysrunc 默认关闭，启用 `innerSysrunc.enabled` 后应显式指定与待测代码匹配的 installer 镜像。HelmChart 使用 `failurePolicy: abort`，失败后检查安装 Job，不自动卸载重装。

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
