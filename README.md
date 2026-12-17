# LoongGPU Kubernetes 动态资源分配驱动

`k8s-loonggpu-dra-driver` 是面向 LoongArch 平台的 Kubernetes 动态资源分配（DRA）驱动，基于 [ROCm/k8s-gpu-dra-driver v1.0.1](https://github.com/ROCm/k8s-gpu-dra-driver/tree/v1.0.1) 开发。

驱动通过 KCD 计算拓扑和 DRM 设备节点识别由 `loonggpu` 管理、同时具备图形和计算能力的 GPU，并通过 `ResourceSlice` 向 Kubernetes 上报整卡资源。设备识别无需配置芯片型号白名单。

工作负载通过 `ResourceClaim` 或 `ResourceClaimTemplate` 申请 `gpu.loongson.cn` 设备类的 GPU，可按显存容量、计算单元数量或 NUMA 拓扑筛选。调度完成后，节点插件通过 CDI 将获配 GPU 的 `card`、`renderD` 和 `/dev/kcd` 设备节点提供给容器，并在资源释放时清理对应配置。

## 运行要求

- **Kubernetes 1.34 及以上**，集群需启用 [动态资源分配（DRA）](https://kubernetes.io/docs/concepts/resource-management/dynamic-resource-allocation/) 并提供 `resource.k8s.io/v1` API。本项目已在 Kubernetes 1.37.0 上验证。
- **LoongArch Linux 节点**，已加载 `loonggpu` 内核驱动，且 GPU 具有可匹配的 KCD 拓扑节点和 DRM 设备。
- **支持并已启用 CDI 的容器运行时**。工作负载镜像需包含应用所需的 GPU 用户态库。

## 项目布局

| 目录 | 用途 |
| --- | --- |
| `api/` | GPU 配置 API 定义与校验 |
| `cmd/` | kubelet 插件、准入 Webhook、设备发现工具和容器探针 |
| `pkg/` | LoongGPU 设备发现、DRA 资源映射和公共组件 |
| `chart/` | 用于部署驱动的 Helm Chart |
| `example/` | 单卡申请、多卡拓扑约束和设备共享示例 |
| `scripts/` | 容器镜像打包脚本 |
| `test/` | 调度、准入、图形渲染和多驱动联调测试 |
| `vendor/` | 构建所需的 Go 依赖 |

## 快速构建

在 Linux/loong64 构建环境中准备 Go 1.26.5 或更高版本和 GNU Make。打包镜像还需要 Python 3。仓库已包含 Go 依赖，可在源码根目录直接执行以下命令。

```bash
# 编译驱动和工具，输出到 bin/
make build

# 运行单元测试和静态检查
make test

# 编译并生成容器镜像归档 bin/image.tar
make image
```

`make image` 默认使用镜像名 `localhost/loonggpu-dra:dev`。可通过 `IMAGE` 指定镜像名和标签。

```bash
make image IMAGE=registry.example.com/loonggpu/k8s-loonggpu-dra-driver:dev
```

构建完成后，在安装了 `loonggpu` 驱动的宿主机上运行 `./bin/discover` 查看可分配的 GPU。镜像导入、Helm 安装和工作负载验证步骤见[部署与验证指南](docs/deployment.md)。
