# LoongGPU DRA 使用指南

完成[部署](deployment.md)后，应用通过 `gpu.loongson.cn` 设备类申请整张 GPU。

| 需求 | 申请方式 |
| --- | --- |
| 每个 Pod 各用一张卡，删除 Pod 时回收 | [使用申请模板](#用模板申请单卡) |
| 保留分配结果，供后续 Pod 复用 | [创建独立申请](#创建独立申请) |
| 挑选型号、驱动版本或物理位置 | [按属性筛选](#按属性筛选) |
| 限定显存、计算单元和 SIMD 单元数量 | [按容量筛选](#按容量筛选) |
| 一个应用使用多张卡 | [申请多张整卡](#申请多张整卡) |
| 多张卡位于相同 NUMA 节点或 PCIe 根 | [约束多卡拓扑](#约束多卡拓扑) |
| 为不同容器分配不同的卡 | [按容器分配设备](#按容器分配设备) |
| 多个容器或 Pod 共用一张卡 | [共享同一份申请](#共享同一份申请) |

## 准备示例和查看设备

在仓库根目录执行以下命令。若使用已有命名空间，可跳过创建步骤，并统一替换后文的 `gpu-demo`。示例使用插件镜像内的 `/probe`。以下命令使用 `k8s-loonggpu-dra-driver:v1.0.0`，如使用自定义镜像，请同步修改示例中的 `image`。每次运行一组示例，检查后先释放设备。

```bash
kubectl create namespace gpu-demo
kubectl get deviceclass gpu.loongson.cn
kubectl get resourceslices --field-selector=spec.driver=gpu.loongson.cn -o yaml
```

按 `spec.nodeName` 找到目标节点。`spec.devices[]` 列出插件上报的设备，其中 `name` 可用于核对分配结果。设备出现在切片里并不表示空闲，已被其他 Claim 分配的整卡仍会列出。

| 切片字段 | 含义 | 筛选时的类型 |
| --- | --- | --- |
| `attributes.type` | 设备类型 `loonggpu` | 字符串 |
| `attributes.productName`、`attributes.deviceID` | 型号、PCI 设备 ID | 字符串 |
| `attributes.driverVersion`、`attributes.driverVersionFull` | 可比较的语义版本、完整驱动版本文本 | 版本、字符串 |
| `attributes.numaNode` | NUMA 节点编号 | 整数 |
| `attributes` 下的 `resource.kubernetes.io/pciBusID`、`resource.kubernetes.io/pcieRoot` | PCI 地址、PCIe 根 | 字符串 |
| `capacity.memory` | 单卡显存 | Quantity，可用 `Gi` 指定单位 |
| `capacity.computeUnits`、`capacity.simdUnits` | 计算单元数、SIMD 单元数 | Quantity，按个数比较 |

缺少可靠数据时，插件会省略对应字段。申请前先按切片中的实际值选择条件。

## 用模板申请单卡

[完整清单](../example/single-gpu.yaml)包含 `ResourceClaimTemplate` 和 Pod。模板将请求放在 `spec.spec.devices.requests` 下。Pod 的 `spec.resourceClaims` 通过 `resourceClaimTemplateName` 引用模板，再由容器引用 Pod 内的名称。

```yaml
# Pod 的 spec 片段
resourceClaims:
  - name: gpu
    resourceClaimTemplateName: lg-single
containers:
  - name: probe
    image: k8s-loonggpu-dra-driver:v1.0.0
    command: ["/probe"]
    resources:
      claims:
        - name: gpu
```

```bash
kubectl -n gpu-demo create -f example/single-gpu.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/lg-single --timeout=90s
kubectl -n gpu-demo logs lg-single
kubectl -n gpu-demo get pod lg-single -o jsonpath='{.status.resourceClaimStatuses}{"\n"}'
kubectl -n gpu-demo delete -f example/single-gpu.yaml
```

Kubernetes 为每个引用模板的 Pod 单独生成 Claim。调度后插件通过 CDI 提供获配 GPU 的 `/dev/dri/cardN`、`/dev/dri/renderDN` 和 `/dev/kcd`。探针成功时输出 `kcd=true` 和 `PASS`。删除 Pod 后，生成的 Claim 随之回收。对 Deployment 或 Job，将 Pod 的 `resourceClaims` 和 `containers` 写入 `spec.template.spec`，确保并发副本有足够的卡可用。

## 创建独立申请

如果要跨 Pod 复用同一张卡，可以单独创建 `ResourceClaim`。新建 `gpu-job.yaml`，用 `---` 分隔申请和使用该申请的 Pod。下面先用探针验证，运行实际应用时替换镜像和启动命令。

```yaml
apiVersion: resource.k8s.io/v1
kind: ResourceClaim
metadata:
  name: job-gpu
spec:
  devices:
    requests:
      - name: accelerator
        exactly:
          deviceClassName: gpu.loongson.cn
          count: 1
---
apiVersion: v1
kind: Pod
metadata:
  name: gpu-job
spec:
  restartPolicy: Never
  resourceClaims:
    - name: gpu
      resourceClaimName: job-gpu
  containers:
    - name: worker
      image: k8s-loonggpu-dra-driver:v1.0.0
      command: ["/probe"]
      resources:
        claims:
          - name: gpu
            request: accelerator
```

| 字段 | 含义与修改方法 |
| --- | --- |
| Claim 的 `metadata.name` | 命名空间内的申请名称。Pod 的 `resourceClaimName` 必须与它一致，两个对象须在同一命名空间。 |
| `spec.devices.requests[].name` | Claim 内的请求名，如 `accelerator`。同一 Claim 可定义多个不同名称的请求。 |
| `exactly.deviceClassName` | 填写插件提供的设备类 `gpu.loongson.cn`。每张卡同时提供图形和计算设备，无需指定访问模式。 |
| `exactly.count` | 本次请求的整卡数，默认 1。申请多卡时，同一节点须有足够的可用设备。 |
| Pod 的 `spec.resourceClaims[].name` | Pod 内的引用名，如 `gpu`。使用模板时将同级的 `resourceClaimName` 换成 `resourceClaimTemplateName`，值填模板名。 |
| `containers[].resources.claims[].name` | 引用 Pod 内的名称 `gpu`。每个需要 GPU 的容器都要声明引用。 |
| `containers[].resources.claims[].request` | 可选，指定 Claim 内的请求名。省略时容器使用该 Claim 的全部请求。 |
| `containers[].image`、`command` | 换成包含所需 GPU 用户态库的 loong64 应用镜像和启动命令。使用镜像默认入口时可删除 `command`。 |

创建工作负载并查看分配结果。独立 Claim 可以等到有 Pod 使用时才分配设备。

```bash
kubectl -n gpu-demo create -f gpu-job.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/gpu-job --timeout=90s
kubectl -n gpu-demo get resourceclaim job-gpu -o yaml
kubectl -n gpu-demo logs -f gpu-job
```

在 `status.allocation.devices.results` 中可以查看请求名、驱动、资源池和设备名。若要复用同一次分配，删除原 Pod 后只创建引用 `job-gpu` 的新 Pod。独立申请会继续占用整卡，结束使用时先删除 Pod，再删除 Claim。

```bash
kubectl -n gpu-demo delete pod gpu-job
kubectl -n gpu-demo delete resourceclaim job-gpu
```

## 按属性筛选

以下各节以 `gpu-job.yaml` 为基础。修改清单后，按上一节的命令重新创建、检查和清理。变更已创建的请求时，先释放旧申请。若使用模板，相同的设备条件写在 `spec.spec.devices` 下。

例如，只接受型号为 LG210、驱动版本至少为 1.0.2 的设备。将 `requests[0]` 中的 `exactly` 替换为以下内容。多个 `selectors` 必须同时满足。

```yaml
exactly:
  deviceClassName: gpu.loongson.cn
  count: 1
  selectors:
    - cel:
        expression: >-
          'productName' in device.attributes['gpu.loongson.cn'] &&
          device.attributes['gpu.loongson.cn'].productName == 'LG210'
    - cel:
        expression: >-
          'driverVersion' in device.attributes['gpu.loongson.cn'] &&
          device.attributes['gpu.loongson.cn'].driverVersion.compareTo(semver('1.0.2')) >= 0
```

每个 `expression` 都是针对单张卡的 CEL 表达式。`in` 先判断属性是否存在。以下表达式可单独替换上面的条件，示例值应按切片修改。

| 选择条件 | CEL 表达式 |
| --- | --- |
| PCI 设备 ID | `'deviceID' in device.attributes['gpu.loongson.cn'] && device.attributes['gpu.loongson.cn'].deviceID == '0x9a10'` |
| 完整驱动版本精确匹配 | `'driverVersionFull' in device.attributes['gpu.loongson.cn'] && device.attributes['gpu.loongson.cn'].driverVersionFull == '1.0.2'` |
| 指定 NUMA 节点 0 | `'numaNode' in device.attributes['gpu.loongson.cn'] && device.attributes['gpu.loongson.cn'].numaNode == 0` |
| 指定 PCI 地址 | `'pciBusID' in device.attributes['resource.kubernetes.io'] && device.attributes['resource.kubernetes.io'].pciBusID == '0000:08:00.0'` |
| 指定 PCIe 根 | `'pcieRoot' in device.attributes['resource.kubernetes.io'] && device.attributes['resource.kubernetes.io'].pcieRoot == 'pci0000:00'` |

PCI 地址只在节点内标识设备。若要定位某台机器上的一张卡，可同时在 Pod 的 `spec.nodeSelector` 中指定该节点的 `kubernetes.io/hostname` 标签值。

## 按容量筛选

[容量示例](../example/capacity.yaml)要求同一张卡至少具有 32 GiB 显存、8 个计算单元和 32 个 SIMD 单元。将下面的 `exactly` 用于独立申请，或直接修改 `example/capacity.yaml` 中的阈值。只需要显存条件时，保留前两行表达式并去掉第二行末尾的 `&&`。

```yaml
exactly:
  deviceClassName: gpu.loongson.cn
  count: 1
  selectors:
    - cel:
        expression: >-
          'memory' in device.capacity['gpu.loongson.cn'] &&
          device.capacity['gpu.loongson.cn'].memory.compareTo(quantity('32Gi')) >= 0 &&
          'computeUnits' in device.capacity['gpu.loongson.cn'] &&
          device.capacity['gpu.loongson.cn'].computeUnits.compareTo(quantity('8')) >= 0 &&
          'simdUnits' in device.capacity['gpu.loongson.cn'] &&
          device.capacity['gpu.loongson.cn'].simdUnits.compareTo(quantity('32')) >= 0
```

```bash
kubectl -n gpu-demo create -f example/capacity.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/lg-capacity --timeout=90s
kubectl -n gpu-demo logs lg-capacity
kubectl -n gpu-demo delete -f example/capacity.yaml
```

容量条件按每张卡单独判断。分配单位始终是整卡，阈值不会限制容器可用的显存或算力。缺少某项容量时，包含该项判断的请求不会匹配这张卡。

## 申请多张整卡

同一容器使用两张条件相同的卡时，将 `gpu-job.yaml` 的请求改为以下内容，Pod 仍引用 `accelerator`。同一节点必须有两张符合条件的空闲卡。检查 Claim 的分配结果，应有两条设备名不同的记录，探针应列出两个 render 节点。

```yaml
requests:
  - name: accelerator
    exactly:
      deviceClassName: gpu.loongson.cn
      count: 2
```

需要分别筛选两张卡时，将请求拆成 `g0` 和 `g1`，分别配置各自的 `exactly.selectors`。若一个容器要使用全部请求，去掉该容器 `resources.claims[]` 中的 `request`，保留 `name`。

## 约束多卡拓扑

### 两张卡位于同一 NUMA 节点

[同 NUMA 示例](../example/same-numa.yaml)允许调度器选择任意 NUMA 节点，但要求两张卡的 `numaNode` 属性都存在且相等。以下是 Claim 的 `spec.devices` 内容。`constraints` 与 `requests` 同级，约束中的 `requests` 列出参与比较的请求名。

```yaml
requests:
  - name: g0
    exactly:
      deviceClassName: gpu.loongson.cn
      count: 1
  - name: g1
    exactly:
      deviceClassName: gpu.loongson.cn
      count: 1
constraints:
  - matchAttribute: gpu.loongson.cn/numaNode
    requests: [g0, g1]
```

```bash
kubectl -n gpu-demo create -f example/same-numa.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/lg-same-numa --timeout=90s
kubectl -n gpu-demo get resourceclaim lg-same-numa -o yaml
kubectl -n gpu-demo logs lg-same-numa
kubectl -n gpu-demo delete -f example/same-numa.yaml
```

对照分配结果中的 `device` 和 ResourceSlice 中的 `name`，检查两张卡的 `numaNode`。该条件只约束 GPU 之间的关系，不设置容器的 CPU 亲和性。

### 两张卡位于同一 PCIe 根

[同 PCIe 根示例](../example/same-pcie.yaml)将 `matchAttribute` 换成 `resource.kubernetes.io/pcieRoot`。若两种拓扑条件都要满足，将以下两条规则放在同一个 `constraints` 列表中。只要求 PCIe 根相同时保留第二条即可。

```yaml
constraints:
  - matchAttribute: gpu.loongson.cn/numaNode
    requests: [g0, g1]
  - matchAttribute: resource.kubernetes.io/pcieRoot
    requests: [g0, g1]
```

```bash
kubectl -n gpu-demo create -f example/same-pcie.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/lg-same-pcie --timeout=90s
kubectl -n gpu-demo get resourceclaim lg-same-pcie -o yaml
kubectl -n gpu-demo logs lg-same-pcie
kubectl -n gpu-demo delete -f example/same-pcie.yaml
```

当两张卡缺少所需属性、属性值不同，或节点上只有一张可用卡时，该节点无法满足请求。若没有其他合适节点，Pod 会保持 `Pending`。

## 按容器分配设备

[双请求示例](../example/two-requests.yaml)在一个模板中定义 `first` 和 `second` 两个请求，各申请一张卡。两个容器都引用 Pod 内的 `gpu`，用 `request` 选择各自的请求。以下是第一个容器的配置片段，第二个容器将 `request` 改为 `second`。

```yaml
resources:
  claims:
    - name: gpu
      request: first
```

```bash
kubectl -n gpu-demo create -f example/two-requests.yaml
kubectl -n gpu-demo wait --for=jsonpath='{.status.phase}'=Succeeded pod/loonggpu-two-requests --timeout=90s
kubectl -n gpu-demo logs loonggpu-two-requests -c first
kubectl -n gpu-demo logs loonggpu-two-requests -c second
kubectl -n gpu-demo delete -f example/two-requests.yaml
```

两个容器各自应看到一个不同的 render 节点。`/dev/kcd` 是公共计算接口，不能用它的路径判断分到了哪张卡。

## 共享同一份申请

共享时只申请一次整卡。使用者共同使用显存和计算资源，插件不划分配额。两个共享示例都设置了 `HOLD=true`，探针输出结果后保持运行一小时，便于同时检查。验证后可直接删除。

### 同一 Pod 内的多个容器

[多容器共享示例](../example/shared-containers.yaml)中，模板只申请一张卡，两个容器的 `resources.claims` 都填写 `- name: gpu`。比较两份日志，render 节点应相同。

```bash
kubectl -n gpu-demo create -f example/shared-containers.yaml
kubectl -n gpu-demo wait --for=condition=Ready pod/lg-shared-containers --timeout=90s
kubectl -n gpu-demo logs lg-shared-containers -c first
kubectl -n gpu-demo logs lg-shared-containers -c second
kubectl -n gpu-demo delete -f example/shared-containers.yaml
```

### 同一命名空间内的多个 Pod

[多 Pod 共享示例](../example/shared-pods.yaml)先创建独立 Claim `lg-shared`，两个 Pod 的 `resourceClaimName` 都填写 `lg-shared`。两个 Pod 应调度到同一节点，日志中的 render 节点应一致。若各自引用同一个模板，Kubernetes 会创建两份不同的申请。

```bash
kubectl -n gpu-demo create -f example/shared-pods.yaml
kubectl -n gpu-demo wait --for=condition=Ready pod/lg-shared-first pod/lg-shared-second --timeout=90s
kubectl -n gpu-demo get pod lg-shared-first lg-shared-second -o wide
kubectl -n gpu-demo get resourceclaim lg-shared -o jsonpath='{.status.reservedFor}{"\n"}'
kubectl -n gpu-demo logs lg-shared-first
kubectl -n gpu-demo logs lg-shared-second
kubectl -n gpu-demo delete pod lg-shared-first lg-shared-second
kubectl -n gpu-demo delete resourceclaim lg-shared
```

## 检查分配结果和排查问题

在删除示例之前检查资源。以下命令以独立申请 `job-gpu` 为例。使用模板时，先从 Pod 的 `status.resourceClaimStatuses` 找到生成的 Claim 名称。

```bash
kubectl -n gpu-demo describe pod gpu-job
kubectl -n gpu-demo get resourceclaim job-gpu -o yaml
kubectl -n gpu-demo get resourceclaims
kubectl get resourceslices --field-selector=spec.driver=gpu.loongson.cn -o yaml
```

| 现象 | 检查方法 |
| --- | --- |
| 独立 Claim 暂无分配结果 | 检查是否已有 Pod 引用它。调度可能在创建消费者后才触发。 |
| Pod 长时间处于 `Pending` | 查看 Pod 事件，核对同一节点上的可用卡数、属性类型、容量和拓扑条件。检查是否有保留的独立 Claim 占用设备。 |
| 镜像无法启动 | 核对节点运行时中的镜像标签及架构。使用自定义镜像名时同步修改示例的 `image`。 |
| 已分配设备但容器缺少设备节点 | 核对容器的 `resources.claims`、请求名、节点插件日志和运行时 CDI 配置。 |
| 打开设备时权限不足 | 检查宿主机设备文件的所属组，按需在 Pod 的 `spec.securityContext.supplementalGroups` 填写对应的数字组 ID。 |
| 探针成功但应用启动失败 | 探针只检查设备访问。确认应用镜像包含与驱动匹配的图形或计算用户态库。 |
