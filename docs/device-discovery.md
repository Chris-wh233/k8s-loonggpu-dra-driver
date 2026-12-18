# LoongGPU 设备发现与上报

插件从 KCD 计算拓扑枚举 GPU，通过 `drm_render_minor` 找到对应的 DRM 渲染节点。只有计算接口和图形接口都可用、且两者指向同一张卡时，插件才将该 GPU 作为整卡资源上报给 Kubernetes。

集显和独显都可能绑定到 `loonggpu-dc`。插件通过 PCI 驱动及其所属的 `loonggpu` 内核模块确认设备归属，通过 KCD 拓扑确认计算能力。新型号只要提供兼容的接口并通过以下检查，就能被识别，无需添加型号白名单。

## 枚举流程

插件先校验 `/dev/kcd`，再扫描 `/sys/class/kcd/kcd/topology/nodes/`。下图展示一次扫描中每个拓扑节点的处理过程。

```mermaid
flowchart TD
    A([读取 KCD 拓扑节点]) --> B{"gpu_id 大于 0？"}
    B -->|是| C["读取 drm_render_minor<br/>匹配 /sys/class/drm/renderD*"]
    C --> D{"KCD 与 DRM 节点<br/>能否唯一匹配？"}
    D -->|是| E["沿 DRM 节点的 device 链接<br/>找到 PCI 设备及同一设备下的 card 节点"]
    E --> F{"是否由 loonggpu 模块管理<br/>且 card、renderD 设备号有效？"}
    F -->|是| G{"厂商 ID、GPU 设备 ID 和<br/>渲染节点次设备号是否一致？"}
    G -->|是| H["读取显存、CU、SIMD、NUMA 等信息"]
    H --> I([加入可分配设备清单])

    B -->|否| X([跳过该节点])
    D -->|否| X
    F -->|否| X
    G -->|否| X

    classDef action fill:#eff6ff,stroke:#4875a8,color:#183b5d
    classDef decision fill:#fff7df,stroke:#b58931,color:#624511
    classDef accepted fill:#dcfce7,stroke:#278354,color:#14532d
    classDef skipped fill:#f1f5f9,stroke:#8795a8,color:#334155
    class A,C,E,H action
    class B,D,F,G decision
    class I accepted
    class X skipped
```

扫描结束后，插件再次读取 `generation_id`。如果扫描期间拓扑发生变化，插件会丢弃本轮结果并重新扫描，最多扫描三次。只有拓扑稳定时，插件才会将设备清单发布到 `ResourceSlice`。若 KCD 不可用或始终无法获得稳定的拓扑，设备清单为空。

## 不同设备的处理结果

| 设备 | DRM 图形接口 | KCD GPU 拓扑节点 | 上报结果 |
| --- | --- | --- | --- |
| LG100 集显 | 完整 | 无 | 不上报 |
| LG210 独显 | 完整 | 有，且唯一匹配 | 上报 |
| 支持 KCD 的新型号集显 | 完整 | 有，且唯一匹配 | 上报 |
| 支持 KCD 的新型号独显 | 完整 | 有，且唯一匹配 | 上报 |
| 仅支持图形渲染的独显 | 完整 | 无 | 不上报 |
| 纯显示控制器 | 缺少渲染节点 | 无 | 不上报 |
| KCD 与 DRM 设备身份不一致的 GPU | 完整 | 有，但校验失败 | 不上报 |
