# LoongGPU DRA 部署指南

## 检查集群和 GPU 节点

在装有 `kubectl` 和 Helm 的管理机上，确认连接到目标集群，并检查 DRA API 和节点架构。安装账号需要有创建集群级资源、RBAC 规则和 DaemonSet 的权限。

```bash
kubectl config current-context
kubectl api-resources --api-group=resource.k8s.io
kubectl get nodes -L kubernetes.io/os,kubernetes.io/arch
```

确认 `resource.k8s.io/v1` 提供 `DeviceClass`、`ResourceSlice`、`ResourceClaim` 和 `ResourceClaimTemplate`。目标节点应为 Linux/loong64，已加载 `loonggpu` 驱动。容器运行时需启用 CDI 并读取 `/etc/cdi`。Chart 使用 kubelet 默认根目录 `/var/lib/kubelet`，若节点自定义了根目录，部署前需同步调整 Chart 中插件注册目录和插件目录的宿主机路径。

## 打包并分发镜像

在[构建环境](../README.md#快速构建)中执行以下命令。

```bash
make image
```

`make image` 编译插件和工具，再调用 `scripts/image.py` 生成 `bin/image.tar`。将 `bin/discover` 和 `bin/image.tar` 复制到每个目标节点，保留 `bin/` 目录结构。在各节点的宿主机上执行以下命令，镜像导入以 containerd 为例。

```bash
./bin/discover
sudo ctr -n k8s.io images import bin/image.tar
sudo crictl images | grep loonggpu-dra
```

检查 `Devices` 中是否列出了预期的 GPU。若为空，查看 `Warnings`，按[设备枚举逻辑](device-discovery.md)核对 KCD 拓扑和 DRM 设备。镜像应出现在 kubelet 使用的容器运行时中。其他运行时需使用对应的镜像导入工具。

## 配置并安装 Helm Chart

在管理机的仓库根目录新建 `loonggpu-values.yaml`。以下配置适用于已在所有目标节点导入镜像的集群。

```yaml
image: k8s-loonggpu-dra-driver:v1.0.0
pullPolicy: Never
nodeSelector:
  kubernetes.io/os: linux
  kubernetes.io/arch: loong64
mountDKMS: true
webhook:
  enabled: false
```

| 参数 | 含义与修改方法 |
| --- | --- |
| `image` | 插件镜像的完整名称和标签。自行指定 `IMAGE` 时，同步修改这里和使用探针的 Pod 镜像。 |
| `pullPolicy` | `Never` 只使用节点已有镜像。使用镜像仓库时，先推送镜像，再填写仓库地址并改为 `IfNotPresent`。 |
| `nodeSelector` | 插件在满足全部标签的节点运行。若仅部分节点有 GPU，可为这些节点添加 `loonggpu=enabled` 标签，并在此处增加 `loonggpu: enabled`。 |
| `mountDKMS` | 只读挂载 `/var/lib/dkms/loonggpu`，供 sysfs 缺少驱动版本时核对模块版本。未使用 DKMS 时可设为 `false`。 |
| `webhook.enabled` | 是否启用申请参数校验服务。启用前需在安装命名空间创建 TLS Secret，证书需覆盖 `loonggpu-webhook.loonggpu-system.svc`。用 `webhook.secret` 指定 Secret 名，用 `webhook.caBundle` 填写 PEM 格式 CA 证书的 Base64 编码。 |

安装到 `loonggpu-system` 命名空间并检查部署结果。

```bash
helm upgrade --install loonggpu ./chart -n loonggpu-system \
  --create-namespace -f loonggpu-values.yaml
kubectl -n loonggpu-system rollout status daemonset/loonggpu-dra
kubectl -n loonggpu-system get pods -o wide
kubectl get deviceclass gpu.loongson.cn
kubectl get resourceslices --field-selector=spec.driver=gpu.loongson.cn -o yaml
```

确认每个目标节点上都有就绪的插件 Pod。按切片的 `spec.nodeName` 找到对应节点，核对 `spec.devices` 中的设备名称、属性和容量。设备类由 Chart 创建，切片由插件发布，用户无需手写这两种资源。

若切片缺失或设备与 `discover` 输出不符，执行 `kubectl -n loonggpu-system logs daemonset/loonggpu-dra` 查看日志。多节点时用 `kubectl -n loonggpu-system logs <插件Pod名>` 查看指定节点。插件启动时枚举设备，驱动加载完成、硬件变更或同标签镜像重新导入后，执行 `kubectl -n loonggpu-system rollout restart daemonset/loonggpu-dra` 并重新核对切片。

安装完成后，按[使用指南](usage.md)运行单卡示例，验证应用能访问 GPU。

## 卸载插件

确认所有命名空间中使用该驱动的工作负载和申请均已清理，再卸载并检查是否有残留切片。

```bash
helm uninstall loonggpu -n loonggpu-system
kubectl get resourceslices --field-selector=spec.driver=gpu.loongson.cn
```
