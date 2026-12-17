# k8s-loonggpu-dra-driver

面向 Linux loong64 的 Kubernetes DRA 整卡驱动，参考 AMD v1.0.1，来源与许可证见 NOTICE、LICENSE。Chart 0.4.0 只提供 gpu.loongson.cn。每次分配完整的 DRM card、renderD 和 /dev/kcd。不同 Claim 竞争同一整卡，多个容器或 Pod 可以共享一个 Claim。

## 准入和设备属性

从 /sys/class/kcd/kcd/topology/nodes 中筛选 gpu_id 非零的 GPU，按 drm_render_minor 唯一匹配 DRM 节点，校验 loonggpu 模块、PCI 厂商、GPU ID 和设备号。产品名来自 gpu_info，仅作为属性。只提供 DRM 的设备不会上报。新型号沿用相同接口时无需添加型号白名单。启动时发布快照，Prepare 前复查身份。设备变更或驱动加载完成后重启插件重新发现。

设备名由 PCI BDF 生成。上报 type、productName、deviceID、可用的 NUMA、PCI Bus ID、PCIe Root 及驱动版本。显存优先采用 KCD 本地显存 bank，缺失时使用 gpu_info。computeUnits、simdUnits 依据 KCD 数据提供。容量用于整卡筛选。驱动未提供的分区能力不模拟。用户态运行时由工作负载提供，多计算卡共享 KCD 的逐卡隔离仍需验证。

## 从旧版迁移

升级前释放使用旧类的工作负载和 Claim。删除 graphics.gpu.loongson.cn 的引用、GpuConfig.access 和依赖 kcd、drmDeviceID、memorySource、driverVersionSource、alu32、alu64 的选择器。旧图形访问不再提供，迁移后的请求会获得 KCD。旧 access 字段由严格解码拒绝。仅选择器的类可用，保留 GpuConfig 类型与默认值、类和 Claim 配置优先级。旧 checkpoint 的 Access 仅在兼容读取和校验时保留，不授予额外权限。

更新镜像、Chart 和可选 Webhook。手动部署时在确认没有使用者后删除旧图形类，更新 gpu.loongson.cn。若沿用 dev 标签，导入新镜像后重启对应工作负载。

## 构建和检查

在 10.130.43.155 的 chris 账户下运行。构建仅在同名容器执行，Go 依赖使用 vendor。bin/discover 仅读取宿主机设备。

```sh
cd /home/chris/dev/k8s-loonggpu-dra-driver
docker exec -w /root/k8s-loonggpu-dra-driver k8s-loonggpu-dra-driver make test image
./bin/discover
sudo ctr -n k8s.io images import bin/image.tar
```

Git 由宿主机挂载目录属主管理。容器 root 若需查看历史，可在仓库中执行 git -c safe.directory=/root/k8s-loonggpu-dra-driver log --oneline。默认镜像为 localhost/loonggpu-dra:dev，导入到所有目标节点。镜像更新后重启 DaemonSet 使新进程生效。

## 部署

在能连接集群且安装 Helm 的客户端使用 chart。也可以在客户端执行 helm template，将输出交给宿主机 kubectl apply -f -。部署仅需一份，示例使用独立命名空间。

```sh
helm upgrade --install loonggpu ./chart -n loonggpu-system --create-namespace
kubectl -n loonggpu-system rollout status ds/loonggpu-dra
kubectl get resourceslices -o yaml
kubectl create -f example/single-gpu.yaml
kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/lg-single --timeout=45s
kubectl logs lg-single
kubectl delete -f example/single-gpu.yaml
```

可选准入服务默认关闭。准备域名为 loonggpu-webhook.<命名空间>.svc 的 TLS 证书和密钥，创建对应 Secret，设置 webhook.enabled=true、webhook.secret 和 webhook.caBundle（PEM CA 的 base64 文本）。准入规则仅匹配本驱动的 Claim 和 Template 配置。节点会独立校验。

仅宿主机联调时可用以下命令替代 DaemonSet。待进程运行后从另一终端创建 chart/templates/deviceclasses.yaml。不可同时启动两种模式。

```sh
sudo ./bin/gpu-kubeletplugin --node-name=zhaixiaojuan-pc --kubeconfig="$HOME/.kube/config"
```

## 验证和回收

- example/claims.yaml 提供独立 Claim。example/single-gpu.yaml 使用模板申请一张卡。capacity.yaml 示例筛选 32 GiB、8 CU 和 32 SIMD，阈值可按需求修改。
- shared-containers.yaml 与 shared-pods.yaml 验证并发共享。探针会保留一小时以便检查，验证后删除对应清单。two-requests.yaml、same-numa.yaml、same-pcie.yaml 需要两张合格卡。
- 在空闲单节点仓库根运行 python3 test/scheduling.py，依赖 PyYAML 和临时命名空间权限。动态核对宿主机发现结果与集群清单，验证单卡、共享、容量和拓扑。单卡时双卡请求预期不可调度。
- 目标机执行 bash test/build-render.sh 在容器内构建图形探针，再创建 test/render.yaml。清单使用本机的库路径及 video、render 组号。探针自动打开获配的唯一 render 节点，成功时打印 PASS RGBA=255,0,255,255。验证后删除清单。
- 先删除测试 Pod、Claim、模板，核对专用 CDI 和 checkpoint 已释放，再卸载 Chart。运行 helm uninstall loonggpu -n loonggpu-system 后检查本驱动残留切片。

## ResourceSlice 准入策略

插件 ServiceAccount 仅能写入本驱动、本节点的切片。可在目标机运行 bash test/validate-slice-policy.sh loonggpu-system，需有创建短期令牌权限。策略使用 Pod 绑定令牌中的节点身份，独立于 Claim Webhook。

## 驱动版本

优先读取 sysfs 模块版本。缺失时比对加载模块与 DKMS loonggpu.ko 的 GNU Build ID，只有唯一版本匹配时才采用。无法验证时省略。Chart 默认只读挂载 /var/lib/dkms/loonggpu，目录不存在时 kubelet 会创建。可用 --set mountDKMS=false 关闭。

## 多驱动验证

在空闲测试节点仓库根运行 bash test/multidriver/run.sh zhaixiaojuan-pc。脚本依赖 docker、sudo、systemd、kubectl 和 $HOME/.kube/config，使用现场仓库路径。脚本在容器内构建测试插件，动态选择本机 GPU 的 PCI 地址，注册同名合成设备，验证单 Claim 按请求注入、checkpoint 和回收。测试插件不打入交付镜像。未测试其他厂商的实体 GPU。
