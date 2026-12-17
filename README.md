# k8s-loonggpu-dra-driver

面向 Linux loong64 的 Kubernetes DRA 整卡驱动。以 loonggpu 内核模块下的 DRM 设备对为发现入口，按 render minor 关联 KCD 计算拓扑。一个节点池只发布每张卡一次。参考版本和许可证见 NOTICE 与 LICENSE。

| DeviceClass | 候选 | CDI 设备 |
|---|---|---|
| gpu.loongson.cn | LG210 且具备 KCD | card、renderD、kcd |
| graphics.gpu.loongson.cn | LG100 和 LG210 | card、renderD |

每个请求须显式选类。属性 productName 取内核 GPU family，现场用户态 LG110 对应 LG100。图形类可能分到 LG210。整卡由独立 Claim 独占，同一个 Claim 可供多个 Pod 使用。使用 CDI 的容器自行提供匹配的用户态驱动。KCD 为共享入口，多计算卡间的访问隔离尚未验证。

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
kubectl create -f example/mixed.yaml
kubectl logs loonggpu-mixed --all-containers --prefix
kubectl delete -f example/mixed.yaml
```

可选准入服务默认关闭。准备域名为 loonggpu-webhook.<命名空间>.svc 的 TLS 证书和密钥，创建对应 Secret，设置 webhook.enabled=true、webhook.secret 和 webhook.caBundle（PEM CA 的 base64 文本）。准入规则仅匹配本驱动的 Claim 和 Template 配置。只有 DeviceClass 可授予 compute，Claim 可收窄为 graphics。节点会独立校验。

仅宿主机联调时可用以下命令替代 DaemonSet。待进程运行后从另一终端创建 chart/templates/deviceclasses.yaml。不可同时启动两种模式。

```sh
sudo ./bin/gpu-kubeletplugin --node-name=zhaixiaojuan-pc --kubeconfig="$HOME/.kube/config"
```

## 验证和回收

- example/claims.yaml 提供独立 Claim，需要 Pod 消费。example/mixed.yaml 使用模板在单 Pod 两容器间按请求分别分配计算和图形卡。
- example/graphics-lg210.yaml 限制现场 NUMA 和 PCIe 根，验证 LG210 可以只注入图形设备。它与 claims.yaml 的图形 Claim 同名，请分别测试。
- test/render.yaml 为目标机专用，依赖现场路径、组号、render 编号和匹配的宿主机用户态库。先在宿主机仓库根执行 bash test/build-render.sh，脚本将开发头和链接库送入容器编译。再执行 kubectl create -f test/render.yaml，查看 kubectl logs loonggpu-render --all-containers --prefix。两容器共享双卡 Claim，均应读回 RGBA=255,0,255,255。
- 设备变化后重启插件重新扫描。每次 Prepare 校验设备身份。只有在所有消费者和测试 Claim 删除、专用 CDI 文件和 checkpoint 条目已清空后再卸载。使用对应的 kubectl delete -f 和 helm uninstall loonggpu -n loonggpu-system，检查遗留的本驱动 ResourceSlice。
- 已在 Kubernetes 1.37.0、containerd 2.1.4、Loongnix 25 和 loonggpu 1.0.2 源码环境完成实机验证。计算探针验证 KCD 版本与进程节点数，尚未运行用户态计算内核。

## 自定义 DeviceClass

仅包含选择器的类可直接使用。没有匹配的 access 时默认按 graphics 注入 DRM 节点，即使选中 LG210 也不授予 KCD。内置 gpu.loongson.cn 仍显式授予 compute。见 example/selector-only.yaml。

### 配置优先级

插件按请求合并默认值、DeviceClass、ResourceClaim（含模板生成的 Claim），后者优先。仅处理当前驱动和对应请求的配置。未指定 requests 时适用于全部请求，主请求名也匹配其 firstAvailable 子请求。同一来源后出现的非空字段优先，省略字段或空字符串继承已有值。每条匹配的配置均须通过严格解码与校验。

当前仅有 access 字段。Claim 省略 access 即继承类设置，指定 graphics 可关闭 KCD，显式声明 compute 会被 Webhook 和节点端拒绝。配置只改变设备注入，调度候选仍由类和请求的选择器决定。example/claim-graphics.yaml 演示选用计算类再收窄访问权限。

## ResourceSlice 准入策略

Chart 0.2.0 默认安装 admissionregistration.k8s.io/v1 ValidatingAdmissionPolicy 和 Binding，独立于可选的 Claim Webhook。仅限制发布命名空间的 loonggpu-dra ServiceAccount。CREATE、UPDATE、DELETE 均要求 Pod 绑定令牌携带唯一节点名，且变更前后的切片都属于本节点和 gpu.loongson.cn。无节点身份时拒绝写入。宿主机模式使用的管理员 kubeconfig 不受此策略约束。部署后可运行 bash test/validate-slice-policy.sh loonggpu-system 验证，需具备创建临时 ServiceAccount 令牌的权限，切片写操作均使用服务端试运行。

## 按容量筛选

example/capacity.yaml 通过图形类在两张整卡中筛选至少 32 GiB 显存、8 CU、32 SIMD 的卡。CEL 先判断字段是否存在，缺少计算拓扑的设备不会引发缺失字段错误。capacity 用于匹配整卡，不会划分显存或 CU。需要 KCD 时改用计算类。单机空闲时运行 python3 test/scheduling.py（依赖 PyYAML、kubectl、创建和删除临时命名空间的权限），按现场设备编号检查实际注入与调度拒绝。

## 两张整卡的拓扑约束

example/same-numa.yaml 与 example/same-pcie.yaml 均使用独立 Claim 的两个请求，通过 constraints.matchAttribute 要求 NUMA 节点或 PCIe 根相同。两者使用图形类以允许 LG100、LG210 同时参与。不同于指定固定属性值，这些约束支持任意相同值。此节点只有两张整卡，参考版四卡 NUMA 示例相应缩减为两卡。两个示例请逐个执行并删除。

## 与参考版申请示例的对应关系

以下清单在已安装 Chart 且已导入探针镜像的测试节点使用。每次只创建一个示例，确认结果后删除同一份清单，再运行下一个。共享示例中的探针打印 PASS 后保留一小时以验证并发访问，测试后可直接删除。

| v1.0.1 示例 | 本仓库 example/ 下的文件 | 验证目标 |
|---|---|---|
| example.yaml | single-gpu.yaml | 模板申请一张 LG210，读取 KCD |
| example-multiple-pod-share.yaml | shared-pods.yaml | 两个 Pod 同时引用同一个独立 Claim |
| example-same-pod-multiple-containers-share.yaml | shared-containers.yaml | 单 Pod 两个容器引用同一个模板生成的 Claim |
| example-numa-aligned-gpus.yaml | same-numa.yaml | 两张整卡位于同一 NUMA 节点 |
| example-two-gpus-same-pcieroot.yaml | same-pcie.yaml | 两张整卡位于同一 PCIe 根 |
| example-partitions-same-parent.yaml、example-partitions-distinct-parents.yaml | 不适用 | 现场驱动没有可独立分配的硬件分区 |

以跨 Pod 共享为例，使用已有测试命名空间执行以下命令。

```sh
kubectl -n loonggpu-test create -f example/shared-pods.yaml
kubectl -n loonggpu-test wait --for=condition=Ready pod/lg-shared-first pod/lg-shared-second --timeout=45s
kubectl -n loonggpu-test logs lg-shared-first
kubectl -n loonggpu-test logs lg-shared-second
kubectl -n loonggpu-test get resourceclaim lg-shared -o yaml
kubectl -n loonggpu-test delete -f example/shared-pods.yaml
```

核对两个容器报告相同 render 节点、KCD 可用，且同一 Claim 的 status.reservedFor 包含两个 Pod。共享不提供算力或显存配额。test/scheduling.py 依次执行容量、拓扑、单卡和共享用例，要求现场 LG100 对应 renderD128，LG210 对应 renderD129。

## 驱动版本

driverVersionFull 优先读取加载模块的 sysfs version。缺少该文件时，从 /var/lib/dkms/loonggpu 下寻找与已加载模块的 GNU Build ID 完全相同的 loonggpu.ko，仅采信唯一匹配的版本。driverVersionSource 为 sysfs 或 dkms-build-id。仅符合语义版本时附加 driverVersion。没有匹配、版本冲突或模块文件压缩时不猜测版本。Chart 0.3.0 默认只读挂载该 DKMS 目录（不存在时由 kubelet 创建目录），可用 --set mountDKMS=false 关闭。

## 图形与计算能力

工作负载 /probe 通过 DRM_IOCTL_LOONGGPU_INFO 查询 activeCU。LG100（用户态 LG110、gsgpu）实测 1 CU，支持图形渲染，当前驱动未提供 KCD。LG210 实测 8 CU，与 KCD 的 32 SIMD、每 CU 4 SIMD 一致。DRM 读数用于诊断。只有 KCD 匹配的设备才会上报计算容量，避免将纯图形访问误判为通用计算。探针查询失败不影响其他检测。

## 多驱动混合申请测试

在目标单节点已部署本版 Chart 和镜像、LG210 空闲时，从宿主机仓库根运行以下命令。需要 docker、sudo、kubectl、systemd 和可供测试插件读取的 $HOME/.kube/config。

```sh
bash test/multidriver/run.sh zhaixiaojuan-pc
```

脚本在开发容器中构建 test/multidriver 下的独立测试驱动，以临时服务注册 peer.dra.example.com，发布与 LG210 同池同名的合成设备。仅在目标测试机运行，Pod 使用只读 hostPath 加载检测程序。测试驱动不打入交付镜像，不识别其他厂商硬件。

一个 ResourceClaim 同时申请 LG210（版本至少 1.0.2、至少 8 CU）和合成设备。三个容器分别消费全部请求、仅 GPU 请求、仅合成请求。实测前两者可用 KCD，合成设备只给相应容器注入 Claim UID 标志。脚本核对分配、设备隔离、CDI 文件、checkpoint 与释放。它验证 Kubernetes 多驱动协作，未测试 AMD 或 NVIDIA 的实体卡及用户态库。
