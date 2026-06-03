# orion-admission-webhooks

admission-hooks 是 k8s 的 api-server 组件提供的校验、修改用户通过 yaml 提交的配置的机制。详情参见[**该文档**](https://kubernetes.io/zh/docs/reference/access-authn-authz/extensible-admission-controllers/)。

`orion-admission-webhooks` 是通过该机制实现的，对 orion 相关 k8s 资源进行一系列自动化操作的组件。目的是使 orion 的使用更加符合 k8s 的常规使用习惯，减少冗余、恼人的设置。

## 部署

目前的实现，要求 k8s 版本 >= 1.16，如确有低于该版本的 k8s 客户需求，请单独提需求进行适配。

部署脚本支持一键部署，只需执行以下命令即可：

```shell
kubectl apply -f deploy/orion_admission_hooks_1.16.yaml
```

## 功能

1. 支持以 k8s 原生体验使用 orion，从 resource limit 中读取配置数值，放到环境变量中；
2. 支持部分常用环境的免配置，Pod 中未设置对应部分环境变量时，设置上对应环境变量的默认值；
3. 设置 namespace 为 orion quota 的 `client-id`，并同步 k8s `ResourceQuota` 到 orion；
4. 支持为 Pod 设置默认的 PostStart 和 PreStop 的 hook；
5. 支持为 Pod 的命令设置 ArgPrefix；
6. 支持为 Pod 挂载 NFS、HostPath，PV 类型的卷；

## 配置

可以使用环境变量、命令行参数、配置文件等方式配置，开关 `orion-admission-hook` 的部分功能。

### 配置项说明

以下以环境变量的方式，对具体配置项进行说明：

| 环境变量                                | 功能项       | 示例值                           | 说明                                                                   |
| :-------------------------------------- | :----------- | :------------------------------- | :--------------------------------------------------------------------- |
| ORION_CONTROLLER                        | controller   | "orionx-controller.orionx:9123"    | orion-controller 连接地址，支持 HA                                     |
| ORION_HOST_IP                           | -            | downwardAPI 引用 `status.hostIP` | 指定当前组件的 HostIP， `>=3.0.0` 必填                                 |
| ORION_VGPU_RESNAME                      | 资源名称     | "virtaitech.com/gpu"             | 虚拟 GPU 数量的 resource 名称                                          |
| ORION_RATIO_RESNAME                     | 资源名称     | "virtaitech.com/ratio"           | 虚拟 GPU ratio 的 resource 名称，置空则不在资源中配资                  |
| ORION_GMEM_RESNAME                      | 资源名称     | "virtaitech.com/gmem"            | 虚拟 GPU 显存的 resource 名称，置空则不在资源中配资                    |
| NVIDIA_GPU_RESNAME                      | 资源名称     | "nvidia.com/gpu"                 | 物理 GPU 数量的 resource 名称                                          |
| ORION_GMEM_UNIT                         | 资源名称     | "1" / "256"                      | 虚拟 GPU 显存单位放大系数，`gmem/=gmem_unit`                           |
| ORION_RESOURCE_RESERVE                  | 开关         | "false"                          | 非预留模式下是否保留resource信息，默认不保留。                         |
| POD_ENV_KEY_VALUE                       | 环境变量注入 | JSON                             | 注入写死的环境变量                                                     |
| POD_ENV_FIELD_REF                       | 环境变量注入 | JSON                             | 注入引用的环境变量                                                     |
| POD_ENV_RESOURCE_REF                    | 环境变量注入 | JSON                             | 注入引用资源配置的环境变量                                             |
| POD_FORCE_ENV_KEY_VALUE                 | 环境变量注入 | JSON                             | 覆盖写入写死的环境变量                                                 |
| POD_FORCE_ENV_FIELD_REF                 | 环境变量注入 | JSON                             | 覆盖写入引用的环境变量                                                 |
| POD_FORCE_ENV_RESOURCE_REF              | 环境变量注入 | JSON                             | 覆盖写入引用资源配置的环境变量                                         |
| POD_FORCE_ENV_GPU_RESOURCE              | 环境变量注入 | "0" / "1"                        | 按需覆盖写入 Orion 相关资源环境变量                                    |
| POD_SCHEDULER_ORION                     | 调度器设置   | "orion-scheduler"                | 如在 `resource.limit` 中申请虚拟 GPU，自动设置更改调度器为我们的       |
| POD_SCHEDULER_NVIDIA                    | 调度器设置   | "orion-scheduler"                | 如在 `resource.limit` 中申请物理 GPU，自动设置更改调度器为我们的       |
| POD_CMD_POST_START                      | 额外命令     | ""                               | Pod 启动时并行执行，`sh -c "xxx"`                                      |
| POD_CMD_PRE_STOP                        | 额外命令     | ""                               | Pod 停止时并行执行，`sh -c "xxx"`                                      |
| POD_CMD_ARG_PREFIX                      | 额外命令     | ""                               | Pod 的 arg 前缀，要求 command 为 `sh -c` 或 `bash -c`                  |
| POD_INJECT_GROUPID_BY_NAME              | 开关         | "false"                          | true: group_id = pod name + container name, false: group_id = uuid   | 
| POD_INJECT_VOLUME_NAME                  | 目录挂载     | ""                               | k8s 挂载卷名称。功能开关，留空则不挂载。                               |
| POD_INJECT_VOLUME_MOUNT_PATH            | 目录挂载     | ""                               | 挂载卷在容器内的目录                                                   |
| POD_INJECT_VOLUME_SOURCE_HOST_PATH      | 目录挂载     | ""                               | 挂载宿主机目录进容器                                                   |
| POD_INJECT_VOLUME_SOURCE_NFS_SERVER     | 目录挂载     | ""                               | 挂载 NFS 进容器，server 与 path 配合使用                               |
| POD_INJECT_VOLUME_SOURCE_NFS_PATH       | 目录挂载     | ""                               | 挂载 NFS 进容器，server 与 path 配合使用                               |
| POD_INJECT_VOLUME_SOURCE_PVC_CLAIM_NAME | 目录挂载     | ""                               | 挂载预创建的 PV 进容器                                                 |
| POD_LABEL_KEY_VALUE                     | 标签注入     | JSON                             | 注入写死的标签                                                         |
| POD_RESOURCE_ORION_TRANSFORM                  | 特定资源名称转换 | JSON                          | 将特定的资源转换成我们的orion虚拟化资源
| QUOTA_ENABLE_SYNC                       | quota 使用   | "0" / "1"                        | 同步 `namespace` 的 `ResourceQuota` 设置到 `orion-controller` 的 quota |
| QUOTA_SYNC_NAME                         | quota 使用   | ""                               | 指定同步的 `ResourceQuota` 名称，留空取 `namespace` 同名配置           |
| POD_PRIVILEGED_ENABLE                   | 加权限       | "false"                          | 给带orion npu（即vnpu）资源的容器加privileged权限                                     |
| LABEL_SYNC                              |  开关        | "false"                          | 是否同步标签开关                                                      |
| LABEL_FILTER_LIST                       | 标签同步筛选列表 | ""                            |  指定仅同步哪些标签,如：'beta.kubernetes.io/os, kubernetes.io/hostname' |

**注意：**

1. 除 `FORCE_ENV_*`，其它功能项都是在原 Pod 没配置对应的东西时才生效
2. `POD_INJECT_VOLUME_SOURCE_*` 的几种类型数据源，只能配置一个

> https://kubernetes.io/zh/docs/tasks/inject-data-application/downward-api-volume-expose-pod-information/#downward-api-%E7%9A%84%E8%83%BD%E5%8A%9B

#### 环境变量可注入的引用点

- spec.nodeName
- spec.serviceAccountName
- status.hostIP
- status.podIP
- status.podIPs
- metadata.namespace
- metadata.name
- metadata.uid
- metadata.labels
  - 可注入全部 labels
  - 可注入单个 label, eg: `metadata.labels['orion']`
- metadata.annotations
  - 可注入全部 annotations
  - 可注入单个 annotation, eg: `metadata.annotations['orion']`

#### 环境变量可注入的引用资源

**只支持 k8s 默认的几种资源，自定义的资源（如：vgpu 数量）都不支持**

- limits.cpu
- limits.memory
- limits.ephemeral-storage
- requests.cpu
- requests.memory
- requests.ephemeral-storage

#### `POD_FORCE_ENV_GPU_RESOURCE` 会写入如下环境变量

- ORION_VGPU
- ORION_RATIO
- ORION_GMEM
- NVIDIA_VISIBLE_DEVICES
  - 双资源池用
