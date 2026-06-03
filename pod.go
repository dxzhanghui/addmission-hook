package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sower-proxy/deferlog"
	"github.com/sower-proxy/deferlog/log"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg/device"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider"
)

type Pod struct {
	Env struct {
		KeyValue        string `default:"{}" usage:"add env with value as default"`
		keyValue        map[string]string
		FieldRef        string `default:"{}" usage:"add env with reference as default"`
		fieldRef        map[string]string
		ResourceRef     string `default:"{}" usage:"add env with resource reference as default"`
		resourceRef     map[string]string
		Overwrite       string `default:"{}"`
		overwrite       map[string]string
		OverwriteFilter string `default:"{}"`
		overwriteFilter map[string][]string
	}
	ForceEnv struct {
		KeyValue        string `default:"{}" usage:"force add env with value"`
		keyValue        map[string]string
		FieldRef        string `default:"{}" usage:"force add env with reference"`
		fieldRef        map[string]string
		ResourceRef     string `default:"{}" usage:"force add env with resource reference"`
		resourceRef     map[string]string
		GPUResource     bool `default:"true" usage:"rewrite orion GPU resource envs"`
		ReservedVGPUEnv bool `default:"false" usage:"reserved the user-configured orionx vgpu env"`
	}
	Scheduler struct {
		Orion  string `default:"orion-scheduler" usage:"use the scheduler as default if pod request orion resource"`
		Nvidia string `default:"orion-scheduler" usage:"use the scheduler as default if pod request nvidia resource"`
		Force  bool   `default:"false" usage:"whether to force scheduler in the pod to be overwritten"`
	}
	Cmd struct {
		PostStart string `default:"" usage:"add lifecycle post start command"`
		PreStop   string `default:"" usage:"add lifecycle pre stop command"`
		ArgPrefix string `default:"" usage:"add prefix for command first arg"`
	}
	InjectVolume struct {
		Name      string `default:"" usage:"inject host path to pod, empty to disable it"`
		MountPath string `default:"" usage:"pod mount path"`
		Source    struct {
			HostPath string `default:"" usage:"node host path"`
			NFS      struct {
				Server string `default:"" usage:"nfs server"`
				Path   string `default:"" usage:"nfs path"`
			} `default:"{}" usage:"nfs config"`
			PVC struct {
				ClaimName string `default:"" usage:"pvc name"`
			}
		}
	}
	Label struct {
		KeyValue string `default:"{}" usage:"add label with value as default"`
		keyValue map[string]string
	}
	InjectGroupid struct {
		ByName bool `default:"false" usage:"inject orion_group_id by pod name and container name"`
	}
	Resource struct {
		OrionTransform string `default:"{}" usage:"force tranform resources"`
		orionTransform map[string]string
		BaiduTransform string `default:"{}" usage:"baidu BML patform resource transfrom"`
		baiduTransform map[string]map[string]string
	}
	Privileged struct {
		Enable bool `default:"false" usage:"add privileged permission for orion pod"`
	}
	Npu struct {
		RpcEnable bool `default:"true" usage:"inject ORION_ENABLE_LPC=1 for vnpu"`
	}
}

func (p *Pod) Valid() (err error) {
	defer func() {
		deferlog.DebugError(err).
			Interface("pod", p).
			Msg("validate pod config")
	}()

	if p.Env.keyValue, err = p.UnmarshalMap(p.Env.KeyValue); err != nil {
		return fmt.Errorf("invalid env value: %w", err)
	}
	if p.Env.fieldRef, err = p.UnmarshalMap(p.Env.FieldRef); err != nil {
		return fmt.Errorf("invalid env field ref: %w", err)
	}
	if p.Env.resourceRef, err = p.UnmarshalMap(p.Env.ResourceRef); err != nil {
		return fmt.Errorf("invalid env resource ref: %w", err)
	}
	if p.Resource.orionTransform, err = p.UnmarshalMap(p.Resource.OrionTransform); err != nil {
		return fmt.Errorf("invalid resource transform map: %w", err)
	}

	if err := json.Unmarshal([]byte(p.Resource.BaiduTransform), &p.Resource.baiduTransform); err != nil {
		return fmt.Errorf("invalid baidu resource transform rules")
	}

	envMap := make(map[string]struct{})
	for k := range p.Env.keyValue {
		if _, ok := envMap[k]; ok {
			return fmt.Errorf("duplicate env: %s", k)
		}
		envMap[k] = struct{}{}
	}

	if p.Env.overwrite, err = p.UnmarshalMap(p.Env.Overwrite); err != nil {
		return fmt.Errorf("invalid env overwrite: %w", err)
	}
	if err := json.Unmarshal([]byte(p.Env.OverwriteFilter), &p.Env.overwriteFilter); err != nil {
		return fmt.Errorf("invalid env overwrite filter: %w", err)
	}

	if p.ForceEnv.keyValue, err = p.UnmarshalMap(p.ForceEnv.KeyValue); err != nil {
		return fmt.Errorf("invalid force env value: %w", err)
	}
	if p.ForceEnv.fieldRef, err = p.UnmarshalMap(p.ForceEnv.FieldRef); err != nil {
		return fmt.Errorf("invalid force env field ref: %w", err)
	}
	if p.ForceEnv.resourceRef, err = p.UnmarshalMap(p.ForceEnv.ResourceRef); err != nil {
		return fmt.Errorf("invalid force env resource ref: %w", err)
	}
	forceEnvMap := make(map[string]struct{})
	for k := range p.Env.keyValue {
		if _, ok := forceEnvMap[k]; ok {
			return fmt.Errorf("duplicate force env: %s", k)
		}
		forceEnvMap[k] = struct{}{}
	}

	if p.InjectVolume.Name != "" {
		if p.InjectVolume.MountPath == "" {
			return fmt.Errorf("inject volume mount path is empty")
		}

		settingCount := 0
		if p.InjectVolume.Source.HostPath != "" {
			settingCount++
		}
		if p.InjectVolume.Source.NFS.Server != "" {
			if p.InjectVolume.Source.NFS.Path == "" {
				return fmt.Errorf("invalid nfs volume: %s", p.InjectVolume.Source.NFS.Server)
			}
			settingCount++
		}
		if p.InjectVolume.Source.PVC.ClaimName != "" {
			settingCount++
		}
		if settingCount != 1 {
			return fmt.Errorf("invalid inject volume setting: %d", settingCount)
		}
	}

	if p.Label.keyValue, err = p.UnmarshalMap(p.Label.KeyValue); err != nil {
		return fmt.Errorf("invalid label value: %w", err)
	}

	return nil
}
func (p *Pod) UnmarshalMap(JSON string) (map[string]string, error) {
	m := make(map[string]string)
	if err := json.Unmarshal([]byte(JSON), &m); err != nil {
		return nil, err
	}

	// trim space
	for k, v := range m {
		if kk := strings.TrimSpace(k); kk != k {
			m[kk] = v
			delete(m, k)
		}
	}
	return m, nil
}

func getDeviceTypeList(limit corev1.ResourceList) []string {
	deviceTypeMap := map[string]int{}
	var deviceType []string
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && quantity.Value() > 0 {
			deviceTypeMap[device.ResourceInfo[key].DeviceType] = 1
		}
	}
	for key := range deviceTypeMap {
		deviceType = append(deviceType, key)
	}
	return deviceType
}
func getNativeCount(limit corev1.ResourceList) (isNative bool, nativeCount resource.Quantity) {
	isNative = false
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && device.ResourceInfo[key].ResourceType == device.ResourceTypeNative && quantity.Value() > 0 {
			isNative = true
			nativeCount = quantity
			return
		}
	}
	return
}

func hasNative(limit corev1.ResourceList) bool {
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && device.ResourceInfo[key].ResourceType == device.ResourceTypeNative && quantity.Value() > 0 {
			return true
		}
	}
	return false
}
func hasOrion(limit corev1.ResourceList) bool {
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && device.ResourceInfo[key].ResourceType == device.ResourceTypeOrionCount && quantity.Value() > 0 {
			return true
		}
	}
	return false
}

const (
	AQoSGuaranteedRatioKey = "virtaitech.com/aqos-guaranteed-ratio"
	AQoSBestEffortRatioKey = "virtaitech.com/aqos-best-effort-ratio"

	ORION_ADAPTIVE_QOS_CLASS_NAME       = "ORION_ADAPTIVE_QOS_CLASS"
	ORION_RATIO_NAME                    = "ORION_RATIO"
	ORION_ADAPTIVE_QOS_CLASS_GUARANTEED = "guaranteed"
	ORION_ADAPTIVE_QOS_CLASS_BESTEFFORT = "besteffort"
)

func getAQoSGuaranteedRatioKey() corev1.ResourceName {
	aqosGRK := os.Getenv("ORION_AQOS_GUARANTEED_RATIO_RESNAME")
	if aqosGRK != "" {
		return corev1.ResourceName(aqosGRK)
	}
	return corev1.ResourceName(pkg.VirtaitechReplace(AQoSGuaranteedRatioKey))
}

func getAQoSBestEffortRatioKey() corev1.ResourceName {
	aqosBRK := os.Getenv("ORION_AQOS_BESTEFFORT_RATIO_RESNAME")
	if aqosBRK != "" {
		return corev1.ResourceName(aqosBRK)
	}
	return corev1.ResourceName(pkg.VirtaitechReplace(AQoSBestEffortRatioKey))
}

func getDeviceMetaByType(deviceType string) *device.DeviceMeta {
	for _, meta := range device.DeviceMetaList {
		if meta.DeviceType == deviceType {
			return &meta
		}
	}
	return nil
}

func getConfDeviceTypeList() []string {
	deviceList := []string{}
	for _, meta := range device.DeviceMetaList {
		deviceList = append(deviceList, meta.DeviceType)
	}
	return deviceList
}

func ratioEnabled(deviceType string) bool {
	meta := getDeviceMetaByType(deviceType)
	if meta == nil {
		return false
	}
	return meta.OrionXRatio != ""
}
func gmemEnabled(deviceType string) bool {
	meta := getDeviceMetaByType(deviceType)
	if meta == nil {
		return false
	}
	return meta.OrionXMem != ""
}
func hasRatio(limit corev1.ResourceList) bool {
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && device.ResourceInfo[key].ResourceType == device.ResourceTypeOrionRatio && quantity.Value() > 0 {
			return true
		}
	}
	return false
}
func hasGmem(limit corev1.ResourceList) bool {
	for key, quantity := range limit {
		if _, ok := device.ResourceInfo[key]; ok && device.ResourceInfo[key].ResourceType == device.ResourceTypeOrionMem && quantity.Value() > 0 {
			return true
		}
	}
	return false
}

const (
	ReasonDeviceConflict           metav1.StatusReason = "Device type conflict"
	ReasonResourcesError           metav1.StatusReason = "Invalid resource"
	ReasonRatioNotSpecified        metav1.StatusReason = "Ratio enabled but not specified"
	ReasonGmemNotSpecified         metav1.StatusReason = "Gmem enabled but not specified"
	ReasonRewriteGmemAndRatioError metav1.StatusReason = "Rewrite gmem and ratio error"
	ReasonProtocolNotSupported     metav1.StatusReason = "Protocol not supported"
)

func (p *Pod) Mutate(req *admissionv1.AdmissionRequest) (_ interface{}, mutate bool, reason metav1.StatusReason, err error) {
	log.Debug().Msg("enter mutate logic")

	pod := &corev1.Pod{}
	start := time.Now()
	defer func() {
		if mutate {
			deferlog.InfoWarn(err).
				Str("ns", req.Namespace).
				Str("name", req.Name).
				Dur("took", time.Since(start)).
				Interface("pod", pod).
				Msg("mutated pod")
		} else {
			deferlog.InfoWarn(err).
				Str("ns", req.Namespace).
				Str("name", req.Name).
				Dur("took", time.Since(start)).
				Msg("mutate pod")
		}
	}()

	if err := json.Unmarshal(req.Object.Raw, pod); err != nil {
		return nil, false, metav1.StatusReasonInternalError, err
	}

	initcontainerLen := len(pod.Spec.InitContainers)
	if initcontainerLen != 0 {
		pod.Spec.Containers = append(pod.Spec.InitContainers, pod.Spec.Containers...)
	}

	podName := pod.Name
	podNameSpace := pod.Namespace

	// slog.Debug(fmt.Sprintf("pod:%s ns:%s do mutate operations", podName, podNameSpace))
	log.Debug().Msgf("pod:%s ns:%s do mutate operations", podName, podNameSpace)
	log.Debug().Msgf("get POD_RESOURCE_ORION_TRANSFORM:%s", conf.Pod.Resource.OrionTransform)

	deviceType := ""
	for idx := range pod.Spec.Containers {

		container := &pod.Spec.Containers[idx]
		if container.Resources.Limits == nil {
			container.Resources.Limits = corev1.ResourceList{}
		}
		if container.Resources.Requests == nil {
			container.Resources.Requests = corev1.ResourceList{}
		}

		//需求6729： 将特定平台下发的虚拟卡资源转换成orion的虚拟卡资源
		//如果小于100那么就是按照小于100来用，如果是大于100的话那必须是整百
		log.Debug().Msgf("get transformMap:%v", conf.Pod.Resource.orionTransform)
		if len(conf.Pod.Resource.orionTransform) >= 1 {
			log.Debug().Msgf("enter transform logic with transformMap:%v", conf.Pod.Resource.orionTransform)
			for src, dst := range conf.Pod.Resource.orionTransform {
				log.Debug().Msgf("get src:%s dst:%s", src, dst)
				quantity, ok := container.Resources.Limits[v1.ResourceName(src)]
				if ok {
					value := quantity.Value()
					log.Debug().Msgf("get value:%d", value)
					cardCount := 0
					cardRatio := 0
					if value < 0 {
						log.Error().Msgf("invalid resource with %s:%d", src, value)
						return nil, false, ReasonResourcesError, fmt.Errorf("get invalid resource:%s", src)
					}
					if value <= 100 {
						cardCount = 1
						cardRatio = int(value)
					} else {
						if value%100 != 0 {
							return nil, false, ReasonResourcesError, fmt.Errorf("get invalid resource:%s", src)
						}
						cardCount = int(value) / 100
						cardRatio = 100
					}
					for _, deviceMeta := range device.DeviceMetaList {
						if deviceMeta.OrionXCount == v1.ResourceName(dst) {
							delete(container.Resources.Limits, v1.ResourceName(src))
							delete(container.Resources.Requests, v1.ResourceName(src))
							container.Resources.Limits[v1.ResourceName(dst)] = resource.MustParse(fmt.Sprintf("%d", cardCount))
							container.Resources.Requests[v1.ResourceName(dst)] = resource.MustParse(fmt.Sprintf("%d", cardCount))
							if deviceMeta.OrionXRatio != "" {
								container.Resources.Limits[v1.ResourceName(deviceMeta.OrionXRatio)] = resource.MustParse(fmt.Sprintf("%d", cardRatio))
								container.Resources.Requests[v1.ResourceName(deviceMeta.OrionXRatio)] = resource.MustParse(fmt.Sprintf("%d", cardRatio))
							}
							log.Info().Msgf("change resource:%s => %s", src, dst)
						}
					}
				}
			}
		}

		//需求6788： 将BML平台下发的虚拟卡资源转换成orion的虚拟卡资源
		log.Debug().Msgf("get POD_RESOURCE_BAIDU_TRANSFORM:%s", conf.Pod.Resource.OrionTransform)
		if len(p.Resource.baiduTransform) > 0 {
			err := p.handleBaiduResourceTransform(container)
			if err != nil {
				slog.Error(fmt.Sprintf("handle baidu resource failed with error:%v", err))
			}
		}

		//将申请的资源和orionx-meta比对。 如果是完全一样的话说明用的资源没有上报卡型号。
		//如果resource和orionx-meta不相同，但是是以orionx-meta里面的资源名为前缀，且后面是以"t4-16g"这种形式来写的话证明其是要申请指定卡名称的资源
		//那么我们先将建立映射关系  "virtaitech.com/gpu-t4-16g": 2   ->   virtaitech.com/gpu
		//将limits和resource里面的内容先替换成orionx-meta对应的内容去处理
		//在处理最后的时候将resource里面的内容再映射回去,如： virtaitech.com/gpu -> "virtaitech.com/gpu-t4-16g": 2

		var specificDeviceNameResourceMap = make(map[v1.ResourceName]v1.ResourceName)

		var deviceAliasMap = make(map[string]RevertMeta)
		// deviceAliasList := make([]RevertMeta, 0)
		var deviceAliasList []string
		var deviceAlias string
		var deviceAliasToGmemMap = make(map[string]int64)
		// var deviceAliasToGmemList []int64
		// var deviceAliasGemem int64
		var specificDeviceName string
		var specificDeviceGmem string
		var specificDeviceGmemListStr string

		log.Debug().Msgf("get resource limits:%v", container.Resources.Limits)
		log.Debug().Msgf("get resource requests:%v", container.Resources.Requests)

		//建立卡型号到orionx-meta的映射
		for name, quantity := range container.Resources.Limits {
			if _, ok := device.ResourceInfo[name]; !ok {
				for resource := range device.ResourceInfo {
					if resource != "" && strings.HasPrefix(name.String(), resource.String()) && strings.HasSuffix(name.String(), "g") {
						//TODO:  加强匹配规则
						aliasName, aliasMeta, gmemNum, err := getAliasAndGmem(name.String(), resource.String())
						if err != nil {
							log.Warn().Msgf("get aliasName:%s gmemNum:%d from:%s:%s with error:%v", aliasName, gmemNum, name, resource, err)
						} else {
							log.Debug().Msgf("get aliasName:%s gmemNum:%d err:%v", aliasName, gmemNum, err)
							deviceAliasMap[aliasName] = aliasMeta
							deviceAliasToGmemMap[aliasName] = gmemNum

							specificDeviceNameResourceMap[resource] = name
							delete(container.Resources.Limits, name)
							container.Resources.Limits[resource] = quantity
						}
					}
				}
			}
		}
		for name, quantity := range container.Resources.Requests {
			if _, ok := device.ResourceInfo[name]; !ok {
				for resource := range device.ResourceInfo {
					if resource != "" && strings.HasPrefix(name.String(), resource.String()) && strings.HasSuffix(name.String(), "g") {
						//TODO:  加强匹配规则
						aliasName, aliasMeta, gmemNum, err := getAliasAndGmem(name.String(), resource.String())
						if err != nil {
							log.Warn().Msgf("get aliasName:%s gmemNum:%d from:%s:%s with error:%v", aliasName, gmemNum, name, resource, err)
						} else {
							log.Debug().Msgf("get aliasName:%s gmemNum:%d err:%v", aliasName, gmemNum, err)
							deviceAliasMap[aliasName] = aliasMeta
							deviceAliasToGmemMap[aliasName] = gmemNum

							specificDeviceNameResourceMap[resource] = name
							delete(container.Resources.Requests, name)
							container.Resources.Requests[resource] = quantity
						}
					}
				}
			}
		}
		log.Debug().Msgf("get resource limits:%v", container.Resources.Limits)
		log.Debug().Msgf("get resource requests:%v", container.Resources.Requests)

		if len(deviceAliasMap) > 1 {
			log.Warn().Msgf("try to request more than one type cards")
		}
		for name := range deviceAliasMap {
			deviceAliasList = append(deviceAliasList, name)
		}
		if len(deviceAliasList) > 0 {
			deviceAlias = deviceAliasList[0]
			deviceAliasGemem := deviceAliasToGmemMap[deviceAlias]
			meta := deviceAliasMap[deviceAlias]
			specificDeviceName = meta.DeviceName
			specificDeviceGmem = strconv.FormatInt(deviceAliasGemem*1024, 10)

			//组件ORION_DEVICE_GMEM_LIST
			tmpGmemStrList := []string{}
			for _, num := range meta.GmemNum {
				tmpGmemStrList = append(tmpGmemStrList, strconv.FormatInt(num*1024, 10))
			}
			specificDeviceGmemListStr = strings.Join(tmpGmemStrList, ",")

		}
		log.Debug().Msgf("get specificDeviceNameResourceMap:%v", specificDeviceNameResourceMap)
		log.Debug().Msgf("get deviceAlias:%s specificDeviceName:%s specificDeviceGmem:%s  specificDeviceGmemList:%s", deviceAlias, specificDeviceName, specificDeviceGmem, specificDeviceGmemListStr)

		log.Debug().Msgf("get container resource Limits:%v", container.Resources.Limits)
		log.Debug().Msgf("get container resource Requests:%v", container.Resources.Requests)

		for _, envVar := range container.Env {
			pkg.SetUserNameFromEnv(envVar.Name, envVar.Value)
		}

		if len(p.Env.overwrite) > 0 && isOverwriteEnv(pod, req, p.Env.overwriteFilter) {
			p.overwriteEnv(container)
			mutate = true
		}

		if container.Resources.Limits == nil {
			continue
		}

		isTemplateBasedVirtualization := false
		// provider differences
		dp := provider.NewDeviceProvider(container, getConfDeviceTypeList())
		if dp != nil {
			if err := dp.PreAction(container, pod); err != nil {
				return nil, false, ReasonResourcesError, err
			}
			if dp.IsTemplateBasedVirtualization() {
				isTemplateBasedVirtualization = true
			}
		}

		log.Debug().Msgf("container limits:%v", container.Resources.Limits)
		log.Debug().Msgf("container request:%v", container.Resources.Requests)

		deviceTypeList := getDeviceTypeList(container.Resources.Limits)
		log.Debug().Msgf("get device type list:%v", deviceTypeList)
		if len(deviceTypeList) > 1 {
			//one container multiple device type,currently not supported
			return nil, false, ReasonDeviceConflict, fmt.Errorf("more than one device types are specified by container %v", deviceTypeList)
		}
		if len(deviceTypeList) == 0 {
			// 说明未指定资源，因此容器中真正使用的资源完全由环境变量指定，admission-webhooks 不做任何处理
			continue
		}
		deviceType = deviceTypeList[0]
		// Nvidia GPU resource
		// isNative := hasNative(container.Resources.Limits)
		isNative, nativeCount := getNativeCount(container.Resources.Limits)
		isOrion := hasOrion(container.Resources.Limits)
		log.Debug().Msgf("pod:%s ns:%s get isNative:%v isOrion:%v", podName, podNameSpace, isNative, isOrion)

		// check if orion-vgpu is enabled
		if !isNative && !isOrion {
			// maybe not enter this case
			log.Debug().Msgf("do noting for pod:%s container:%s ", podName, container.Name)
			continue
		}

		// // do not inject the orion envs when using the vendor's Template-based virtualization
		// if isOrion && dp.IsTemplateBasedVirtualization() {
		// 	isOrion = false
		// 	isNative = true
		// }

		envs, err := p.SetEnvs(container)
		if err != nil {
			return nil, false, metav1.StatusReasonInternalError, fmt.Errorf("set env failed, err: %s", err)
		}
		container.Env = envs

		// inject ORION_GROUP_ID if not set
		var grouIdExist = false
		for _, env := range container.Env {
			if env.Name == string(orionctl.GroupID) {
				grouIdExist = true
				break
			}
		}
		if !grouIdExist {
			log.Debug().Msgf("get POD_INJECT_GROUPID_BY_NAME:%v", conf.Pod.InjectGroupid.ByName)
			if conf.Pod.InjectGroupid.ByName {
				if pod.Name == "" {
					if pod.GenerateName != "" {
						nameSuffix := generatePodNameSuffix()
						pod.Name = pod.GenerateName + nameSuffix
						log.Debug().Msgf("get podName:%s  generateName:%s nameSuffix:%s container name:%s", pod.Name, pod.GenerateName, nameSuffix, container.Name)
					} else {
						slog.Warn("pod name and generate name is null")
					}
				}
				if pod.Name != "" && container.Name != "" {
					groupId := pod.Name + "-" + container.Name
					container.Env = p.mergeContainerEnv(container, map[string]corev1.EnvVar{
						string(orionctl.GroupID): {Value: groupId},
					})
					log.Debug().Msgf("inject orion group_id:%s", groupId)
				} else {
					slog.Warn("inject groupid using pod name:%s and container name:%s failed", pod.Name, container.Name)
					newUUID, err := uuid.NewUUID()
					if err != nil {
						return nil, false, metav1.StatusReasonInternalError, fmt.Errorf("set group id env failed, err: %s", err)
					}
					container.Env = p.mergeContainerEnv(container, map[string]corev1.EnvVar{
						string(orionctl.GroupID): {Value: newUUID.String()},
					})
					log.Debug().Msgf("inject orion groupId:%s", newUUID.String())
				}
			} else {
				newUUID, err := uuid.NewUUID()
				if err != nil {
					return nil, false, metav1.StatusReasonInternalError, fmt.Errorf("set group id env failed, err: %s", err)
				}
				container.Env = p.mergeContainerEnv(container, map[string]corev1.EnvVar{
					string(orionctl.GroupID): {Value: newUUID.String()},
				})
				log.Debug().Msgf("inject orion groupId:%s", newUUID.String())
			}
		}

		for _, env := range container.Env {
			// 在 resources.limits 中声明了资源，同时还希望 ORION_DEVICE_TYPE=MIXED 是不行的
			if env.Name == string(orionctl.DeviceType) && string(env.Value) == "MIXED" {
				return nil, false, ReasonDeviceConflict, fmt.Errorf("the '%s' type not supported when resources specified", env.Value)
			}

			// 当用户要求使用 cudax 时，只允许指定设备类型为 GPU、DCU 或者 MIXED
			// 设备分配由调度器（预留）或者运行时（非预留）自动决定
			if env.Name == string(orionctl.Protocol) && strings.Contains(strings.ToLower(env.Value), "cudax") {
				if !slices.Contains([]string{"MIXED", "GPU", "DCU"}, deviceType) {
					return nil, false, ReasonProtocolNotSupported, fmt.Errorf("protocol(%s) not supported when device type(%s) required", env.Value, deviceType)
				}
			}
		}

		// AQoS
		guaranteedQuantity, isAQoSGuaranteed := container.Resources.Limits[getAQoSGuaranteedRatioKey()]
		bestEffortQuantity, isAQoSBestEffort := container.Resources.Limits[getAQoSBestEffortRatioKey()]
		if (isAQoSBestEffort || isAQoSGuaranteed) && isOrion {
			return nil, false, ReasonRatioNotSpecified, fmt.Errorf("pod %s/%s resource ratio invalid: ratio and aqos ratio can not be used together", pod.Namespace, pod.Name)
		}

		aqosEnvs := make(map[string]corev1.EnvVar)
		if isAQoSGuaranteed {
			aqosEnvs[ORION_ADAPTIVE_QOS_CLASS_NAME] = corev1.EnvVar{
				Value: ORION_ADAPTIVE_QOS_CLASS_GUARANTEED,
			}
			aqosEnvs[ORION_RATIO_NAME] = corev1.EnvVar{
				Value: guaranteedQuantity.String(),
			}
		}
		if isAQoSBestEffort {
			aqosEnvs[ORION_ADAPTIVE_QOS_CLASS_NAME] = corev1.EnvVar{
				Value: ORION_ADAPTIVE_QOS_CLASS_BESTEFFORT,
			}
			aqosEnvs[ORION_RATIO_NAME] = corev1.EnvVar{
				Value: bestEffortQuantity.String(),
			}
		}

		if pod.Spec.SchedulerName == "" || pod.Spec.SchedulerName == "default-scheduler" || p.Scheduler.Force {
			if isOrion {
				pod.Spec.SchedulerName = p.Scheduler.Orion
				mutate = true
			}
			if isNative {
				pod.Spec.SchedulerName = p.Scheduler.Nvidia
				mutate = true
			}
		}

		runtimeDefined, runtimeVar := isRuntimeClassDefined(container)
		slog.Debug(fmt.Sprintf("get runtime class:%v", pod.Spec.RuntimeClassName))
		if runtimeDefined && runtimeVar != "" {
			pod.Spec.RuntimeClassName = &runtimeVar
			slog.Debug(fmt.Sprintf("inject runtime str:%v and pod.spec.runtimeClassName:%v", runtimeVar, pod.Spec.RuntimeClassName))
		}

		{
			// initContainers does not support Lifecycle field
			if idx-initcontainerLen >= 0 {
				if container.Lifecycle == nil {
					container.Lifecycle = &corev1.Lifecycle{}
				}
				if conf.Pod.Cmd.PostStart != "" && container.Lifecycle.PostStart == nil {
					container.Lifecycle.PostStart = &corev1.LifecycleHandler{
						Exec: &corev1.ExecAction{
							Command: []string{"/bin/sh", "-c", conf.Pod.Cmd.PostStart},
						},
					}
					mutate = true
				}
				if conf.Pod.Cmd.PreStop != "" && container.Lifecycle.PreStop == nil {
					container.Lifecycle.PreStop = &corev1.LifecycleHandler{
						Exec: &corev1.ExecAction{
							Command: []string{"/bin/sh", "-c", conf.Pod.Cmd.PreStop},
						},
					}
					mutate = true
				}
			}
			if conf.Pod.Cmd.ArgPrefix != "" && len(container.Args) > 0 {
				container.Args[0] = conf.Pod.Cmd.ArgPrefix + container.Args[0]
				mutate = true
			}
		}

		{
			extraEnvs := make(map[string]corev1.EnvVar)
			if p.ForceEnv.GPUResource {
				if isOrion {
					extraEnvs["ORION_DEVICE_ENABLE"] = corev1.EnvVar{
						Value: strconv.Itoa(1),
					}
				}
				if isNative {
					extraEnvs["ORION_DEVICE_ENABLE"] = corev1.EnvVar{
						Value: strconv.Itoa(0),
					}
				}
				extraEnvs["ORION_DEVICE_TYPE"] = corev1.EnvVar{
					Value: deviceType,
				}

				for name, quantity := range container.Resources.Limits {
					if resourceInfo, ok := device.ResourceInfo[name]; ok && quantity.Value() > 0 {
						if resourceInfo.ResourceEnvName == "" {
							continue
						}

						// support k8s-like memory usage
						if resourceInfo.ResourceType == device.ResourceTypeOrionMem {
							ok, err := pkg.HandleMemValue(&quantity, resourceInfo.ResourceGmemUnit)
							if err != nil {
								return nil, false, reason, err
							}
							if ok {
								container.Resources.Limits[name] = quantity
								container.Resources.Requests[name] = quantity
								mutate = true
							}
						}

						if !p.ForceEnv.ReservedVGPUEnv || !hasOrionVGPU(container) {
							extraEnvs[resourceInfo.ResourceEnvName] = corev1.EnvVar{
								Value: strconv.FormatInt(quantity.Value(), 10),
							}
						}
						//todo
						if resourceInfo.ResourceType == device.ResourceTypeOrionMem {
							extraEnvs[resourceInfo.ResourceEnvName] = corev1.EnvVar{
								Value: strconv.FormatInt(quantity.Value()*int64(resourceInfo.ResourceGmemUnit), 10),
							}
						}
						if resourceInfo.ResourceType == device.ResourceTypeOrionRatio {
							if resourceInfo.ResourceRatioUnit == 0 {
								resourceInfo.ResourceRatioUnit = 1
							}
							if quantity.Value()*int64(resourceInfo.ResourceRatioUnit) > 100 {
								return nil, false, reason, fmt.Errorf("pod %s/%s value of resource %s is invalid,current ratio unit is %d,total requested ratio %d cannot exceed 100", pod.Namespace, pod.Name, name, resourceInfo.ResourceRatioUnit, quantity.Value()*int64(resourceInfo.ResourceRatioUnit))
							}
							extraEnvs[resourceInfo.ResourceEnvName] = corev1.EnvVar{
								Value: strconv.FormatInt(quantity.Value()*int64(resourceInfo.ResourceRatioUnit), 10),
							}
						}
					}
				}

				// if isNative || (deviceType == "NPU" && isTemplateBasedVirtualization) {
				nativeEnv := getDeviceEnvByDeviceType(deviceType)
				if nativeEnv != "" {
					extraEnvs[nativeEnv] = corev1.EnvVar{
						ValueFrom: &corev1.EnvVarSource{
							FieldRef: &corev1.ObjectFieldSelector{
								FieldPath: "metadata.annotations['" + getGPUAnnotation(idx) + "']",
							},
						},
					}
				}

				driverCapEnv := getDriverCapEnvByDeviceType(deviceType)
				if driverCapEnv != "" {
					extraEnvs[driverCapEnv] = corev1.EnvVar{
						Value: "all",
					}
				}
				if !p.envExist(container, "ORION_RAW_DEVICE_MODE") {
					extraEnvs["ORION_RAW_DEVICE_MODE"] = corev1.EnvVar{
						ValueFrom: &corev1.EnvVarSource{
							FieldRef: &corev1.ObjectFieldSelector{
								FieldPath: "metadata.annotations['ORION_RAW_DEVICE_MODE']",
							},
						},
					}
				}
			}
			for k, v := range aqosEnvs {
				extraEnvs[k] = v
			}

			container.Env = p.mergeContainerEnv(container, extraEnvs)
			mutate = true
		}

		if p.InjectVolume.Name != "" {
			container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
				Name:      p.InjectVolume.Name,
				MountPath: p.InjectVolume.MountPath,
			})
			mutate = true
		}

		{
			clientID, err := pkg.GetOrionClientIDByEnvironmentVariables(pod, container)
			if err != nil {
				slog.Error(fmt.Sprintf("failed to get clientID: %s", err), "pod", pod, "container", container)
			}
			if clientID != "" {
				guiEnv := &orionctl.GUIEnvs{
					ClientID: clientID,
				}
				guiEnvs, err := guiEnv.GetEnvs()
				if err != nil {
					slog.Error(fmt.Sprintf("failed to get gui envs: %s", err))
					continue
				}
				container.Env = p.mergeContainerEnv(container, pkg.GuiEnvsToContainerEnvs(guiEnvs))
				mutate = true
			}
		}

		// Remove AQoS resources
		newRequest := corev1.ResourceList{}
		for key, quantity := range container.Resources.Requests {
			if key == getAQoSGuaranteedRatioKey() || key == getAQoSBestEffortRatioKey() {
				continue
			}
			newRequest[key] = quantity
		}
		container.Resources.Requests = newRequest
		newLimit := corev1.ResourceList{}
		for key, quantity := range container.Resources.Limits {
			if key == getAQoSGuaranteedRatioKey() || key == getAQoSBestEffortRatioKey() {
				continue
			}
			newLimit[key] = quantity
		}
		if isAQoSGuaranteed && !isNonReserved(container) && ratioEnabled(deviceType) {
			for name, s := range device.ResourceInfo {
				if s.ResourceType == device.ResourceTypeOrionRatio && s.DeviceType == deviceType {
					newLimit[name] = guaranteedQuantity
				}
			}
		}
		container.Resources.Limits = newLimit

		if !isAQoSBestEffort && !isAQoSGuaranteed {
			//npu template virtualization mode skip this check
			if ratioEnabled(deviceType) && !hasRatio(container.Resources.Limits) && isOrion && !(deviceType == "NPU" && isTemplateBasedVirtualization) {
				return nil, false, ReasonRatioNotSpecified, fmt.Errorf("pod %s/%s resource ratio invalid: ratio is enabled but not specified while it is an orion container", pod.Namespace, pod.Name)
			}
		}

		//npu template virtualization mode skip this check
		if gmemEnabled(deviceType) && !hasGmem(container.Resources.Limits) && isOrion && !(deviceType == "NPU" && isTemplateBasedVirtualization) {
			return nil, false, ReasonGmemNotSpecified, fmt.Errorf("pod %s/%s resource gmem invalid: gmem is enabled but not specified while it is an orion container", pod.Namespace, pod.Name)
		}
		if err := RewriteGmemAndRatioResources(container); err != nil {
			return nil, false, ReasonRewriteGmemAndRatioError, fmt.Errorf("failed to rewrite orion gmem and ratio resources: %w", err)
		}

		if p.Privileged.Enable {
			log.Debug().Msgf("privileged enabled")
			log.Debug().Msgf("get deviceType:%s isOrion:%v", deviceType, isOrion)
			//只对使用虚拟化npu卡的容器加特权模式
			if deviceType == "NPU" && isOrion {
				privilegedFlag := true
				if container.SecurityContext == nil {
					container.SecurityContext = &corev1.SecurityContext{}
				}
				container.SecurityContext.Privileged = &privilegedFlag
				mutate = true
			}
		} else {
			log.Debug().Msgf("peivilege not enbaled")
		}
		if p.Npu.RpcEnable {
			slog.Debug(fmt.Sprintf("npu rpcEnable:%v", p.Npu.RpcEnable))
			if deviceType == "NPU" && isOrion {
				envs := make(map[string]corev1.EnvVar)
				envs["ORION_ENABLE_LPC"] = corev1.EnvVar{
					Value: "0",
				}
				container.Env = p.mergeContainerEnv(container, envs)
				mutate = true
			}
		}

		//bug-4266：如果是非预留模式，需要强制将和orion相关的resource.request去掉
		log.Debug().Msgf("if reserve resource info under no reserve mode:%v", conf.Orion.ResourceReserve)
		if isNonReserved(container) && hasOrion(container.Resources.Requests) && !conf.Orion.ResourceReserve {
			newRequest := corev1.ResourceList{}
			for key, quantity := range container.Resources.Requests {
				if _, ok := device.ResourceInfo[key]; !ok || (ok && (device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionCount && device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionRatio && device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionMem)) {
					newRequest[key] = quantity
				}
			}
			container.Resources.Requests = newRequest

			newLimit := corev1.ResourceList{}
			for key, quantity := range container.Resources.Limits {
				if _, ok := device.ResourceInfo[key]; !ok || (ok && (device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionCount && device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionRatio && device.ResourceInfo[key].ResourceType != device.ResourceTypeOrionMem)) {
					newLimit[key] = quantity
				}
			}
			container.Resources.Limits = newLimit
			mutate = true
		}

		//在这儿还需要将资源映射回来
		for name, quantity := range container.Resources.Limits {
			if s, ok := specificDeviceNameResourceMap[name]; ok {
				delete(container.Resources.Limits, name)
				container.Resources.Limits[s] = quantity
			}
		}
		for name, quantity := range container.Resources.Requests {
			if s, ok := specificDeviceNameResourceMap[name]; ok {
				delete(container.Resources.Requests, name)
				container.Resources.Requests[s] = quantity
			}
		}
		//根据map去区分申请的是物理卡还是虚拟卡，然后注入环境变量
		//注意要注入环境变量：
		/*
			# 申请的是物理卡的话会注入该变量
			ORION_NATIVE_DEVICE_ENABLE=true
			# 要注入卡类型
			ORION_DEVICE_TYPE=GPU

			#注入物理卡数量， 虚拟卡已经有了ORION_VGPU
			ORION_DEVICE_COUNT=1

			# 下面3个都传
			# 注入卡名称
			ORION_DEVICE_NAME="Tesla T4"

			# 注入卡规格MB
			ORION_DEVICE_GMEM=24*1024

			# 注入显卡规格列表MB
			ORION_DEVICE_GMEM_LIST=16*1024,24*1024

		*/
		// for metaName, resourceName := range specificDeviceNameResourceMap {
		// 	if meta, ok := ResourceInfo[metaName]; ok {
		// 		meta.ResourceType
		// 	}
		// }

		if len(specificDeviceNameResourceMap) >= 1 {
			aliasEnvs := make(map[string]corev1.EnvVar)
			aliasEnvs["ORION_DEVICE_NAME"] = corev1.EnvVar{
				Value: specificDeviceName,
			}
			aliasEnvs["ORION_DEVICE_GMEM"] = corev1.EnvVar{
				Value: specificDeviceGmem,
			}
			aliasEnvs["ORION_DEVICE_GMEM_SPEC_LIST"] = corev1.EnvVar{
				Value: specificDeviceGmemListStr,
			}

			if isNative {
				aliasEnvs["ORION_NATIVE_DEVICE_ENABLE"] = corev1.EnvVar{
					Value: "true",
				}
				aliasEnvs["ORION_DEVICE_COUNT"] = corev1.EnvVar{
					Value: nativeCount.String(),
				}
			}

			for resourceName, specificName := range specificDeviceNameResourceMap {
				if quantity, ok := container.Resources.Limits[resourceName]; ok {
					delete(container.Resources.Limits, resourceName)
					container.Resources.Limits[specificName] = quantity
				}

				if quantity, ok := container.Resources.Requests[resourceName]; ok {
					delete(container.Resources.Requests, resourceName)
					container.Resources.Requests[specificName] = quantity
				}
			}
			container.Env = p.mergeContainerEnv(container, aliasEnvs)

			log.Debug().Msgf("get resource limits:%v", container.Resources.Limits)
			log.Debug().Msgf("get resource requests:%v", container.Resources.Requests)
		}

	}

	pod.Spec.InitContainers = pod.Spec.Containers[:initcontainerLen]
	pod.Spec.Containers = pod.Spec.Containers[initcontainerLen:]

	if p.InjectVolume.Name != "" {
		pod.Spec.Volumes = p.AddVolume(pod.Spec.Volumes)
	}
	if p.Label.KeyValue != "" {
		for key, val := range p.Label.keyValue {
			pod.Labels[key] = val
		}
	}

	log.Debug().Msgf("ns:%s name:%s mutate:%v pod:%v", req.Namespace, pod.Name, mutate, pod)
	return pod, mutate, metav1.StatusReasonUnknown, nil
}

func isNonReserved(container *corev1.Container) bool {
	for _, envVar := range container.Env {
		if envVar.Name == pkg.UserNameReplace("ORION_RESERVED") && (envVar.Value == "true" || envVar.Value == "1" || envVar.Value == "T") {
			return false
		}
	}
	return true
}

func isRuntimeClassDefined(container *corev1.Container) (bool, string) {
	for _, envVar := range container.Env {
		if envVar.Name == pkg.UserNameReplace("ORION_RUNTIME") {
			return true, envVar.Value
		}
	}
	return false, ""
}

func hasOrionVGPU(container *corev1.Container) bool {
	for _, envVar := range container.Env {
		if envVar.Name == pkg.UserNameReplace("ORION_VGPU") {
			return true
		}
	}
	return false
}

func getDeviceEnvByDeviceType(deviceType string) string {
	switch deviceType {
	case "GPU":
		return "NVIDIA_VISIBLE_DEVICES"
	case "MLU":
		return "CAMBRICON_VISIBLE_DEVICES"
	case "DCU":
		return "HYGON_VISIBLE_DEVICES"
	case "AMDGPU":
		return "AMD_VISIBLE_DEVICES"
	case "NPU":
		return "ASCEND_VISIBLE_DEVICES"
	case "DENGLIN_GPU":
		return "DENGLIN_VISIBLE_DEVICES"
	case "ILUVATAR_GPU":
		return "ILUVATAR_VISIBLE_DEVICES"
	case "GCU":
		return "ENFLAME_VISIBLE_DEVICES"
	case "XPU":
		return "CXPU_VISIBLE_DEVICES"
	case "PPU":
		return "PPU_VISIBLE_DEVICES"
	}
	return ""
}

func getDriverCapEnvByDeviceType(deviceType string) string {
	switch deviceType {
	case "GPU":
		return "NVIDIA_DRIVER_CAPABILITIES"
	case "MLU":
		return ""
	case "DCU":
		return ""
	case "AMDGPU":
		return ""
	case "NPU":
		return ""
	case "DENGLIN_GPU":
		return ""
	case "ILUVATAR_GPU":
		return ""
	case "GCU":
		return ""
	case "XPU":
		return ""
	}
	return ""
}

func (p *Pod) envExist(container *corev1.Container, target string) bool {
	for _, env := range container.Env {
		if env.Name == target {
			return true
		}
	}

	return false
}

func (p *Pod) SetEnvs(container *corev1.Container) ([]corev1.EnvVar, error) {
	envMap := make(map[string]corev1.EnvVar)
	for _, env := range container.Env {
		envMap[env.Name] = env
	}

	// set env from force env settings
	for k, v := range p.ForceEnv.keyValue {
		pkg.SetUserNameFromEnv(k, v)
		envMap[k] = corev1.EnvVar{
			Value: v,
		}
	}
	for k, v := range p.ForceEnv.fieldRef {
		envMap[k] = corev1.EnvVar{
			ValueFrom: &corev1.EnvVarSource{
				FieldRef: &corev1.ObjectFieldSelector{
					APIVersion: "v1",
					FieldPath:  v,
				},
			},
		}
	}
	for k, v := range p.ForceEnv.resourceRef {
		envMap[k] = corev1.EnvVar{
			ValueFrom: &corev1.EnvVarSource{
				ResourceFieldRef: &corev1.ResourceFieldSelector{
					ContainerName: container.Name,
					Resource:      v,
				},
			},
		}
	}

	if hasOrion(container.Resources.Limits) {
		// set env from default env settings
		for k, v := range p.Env.keyValue {
			if _, ok := envMap[k]; !ok {
				pkg.SetUserNameFromEnv(k, v)
				envMap[k] = corev1.EnvVar{
					Value: v,
				}
			}
		}
		for k, v := range p.Env.fieldRef {
			if _, ok := envMap[k]; !ok {
				envMap[k] = corev1.EnvVar{
					ValueFrom: &corev1.EnvVarSource{
						FieldRef: &corev1.ObjectFieldSelector{
							APIVersion: "v1",
							FieldPath:  v,
						},
					},
				}
			}
		}
		for k, v := range p.Env.resourceRef {
			if _, ok := envMap[k]; !ok {
				envMap[k] = corev1.EnvVar{
					ValueFrom: &corev1.EnvVarSource{
						ResourceFieldRef: &corev1.ResourceFieldSelector{
							ContainerName: container.Name,
							Resource:      v,
						},
					},
				}
			}
		}
	}
	return p.mergeContainerEnv(container, envMap), nil
}

func (p *Pod) mergeContainerEnv(container *corev1.Container, extras map[string]corev1.EnvVar) []corev1.EnvVar {
	envMap := make(map[string]corev1.EnvVar)
	// transmits env from pod to container
	for _, env := range container.Env {
		envMap[env.Name] = env
	}
	// set env from extra env settings
	for k, v := range extras {
		envMap[pkg.UserNameReplace(k)] = v
	}
	// regenerate k8s env
	envs := make([]corev1.EnvVar, 0, len(envMap))
	for envName, env := range envMap {
		env.Name = envName

		isMatch := false
		for e := range container.Env {
			if container.Env[e].Name == envName {
				container.Env[e] = env
				isMatch = true
				break
			}
		}
		if !isMatch {
			envs = append(envs, env)
		}
	}
	sort.Slice(envs, func(i, j int) bool {
		return (envs)[i].Name < (envs)[j].Name
	})

	return append(container.Env, envs...)
}

func (p *Pod) AddVolume(podVolumes []corev1.Volume) []corev1.Volume {
	switch {
	case p.InjectVolume.Source.HostPath != "":
		podVolumes = append(podVolumes, corev1.Volume{
			Name: p.InjectVolume.Name,
			VolumeSource: corev1.VolumeSource{
				HostPath: &corev1.HostPathVolumeSource{
					Path: p.InjectVolume.Source.HostPath,
				},
			},
		})
	case p.InjectVolume.Source.NFS.Server != "":
		podVolumes = append(podVolumes, corev1.Volume{
			Name: p.InjectVolume.Name,
			VolumeSource: corev1.VolumeSource{
				NFS: &corev1.NFSVolumeSource{
					Server:   p.InjectVolume.Source.NFS.Server,
					Path:     p.InjectVolume.Source.NFS.Path,
					ReadOnly: true,
				},
			},
		})
	case p.InjectVolume.Source.PVC.ClaimName != "":
		podVolumes = append(podVolumes, corev1.Volume{
			Name: p.InjectVolume.Name,
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
					ClaimName: p.InjectVolume.Source.PVC.ClaimName,
					ReadOnly:  true,
				},
			},
		})
	}
	return podVolumes
}

func getGPUAnnotation(idx int) string {
	return fmt.Sprintf(pkg.VirtaitechReplace("virtaitech.com/native-gpu-container-%d"), idx)
}

func (p *Pod) overwriteEnv(container *corev1.Container) {
	for k, v := range p.Env.overwrite {
		var exist bool
		for i, envVar := range container.Env {
			if envVar.Name == pkg.UserNameReplace(k) {
				container.Env[i].Value = v
				exist = true
			}
		}
		if !exist {
			container.Env = append(container.Env, corev1.EnvVar{
				Name:  pkg.UserNameReplace(k),
				Value: v,
			})
		}
	}
}

func isOverwriteEnv(pod *corev1.Pod, req *admissionv1.AdmissionRequest, filter map[string][]string) bool {
	if appName, ok := pod.Labels["app"]; ok {
		for _, prefix := range filter["app_label_prefix"] {
			if strings.HasPrefix(appName, prefix) {
				return false
			}
		}
	}
	for _, label := range filter["labels"] {
		if _, ok := pod.Labels[label]; ok {
			return false
		}
	}
	for _, name := range filter["pod_name_contains"] {
		if pod.Name == "" && strings.Contains(pod.GenerateName, name) {
			return false
		}
		if strings.Contains(pod.Name, name) {
			return false
		}
	}
	for _, name := range filter["namespaces"] {
		if pod.Namespace == "" && req.Namespace == name {
			return false
		}
		if pod.Namespace == name {
			return false
		}
	}
	return true
}

func RewriteGmemAndRatioResources(container *corev1.Container) error {
	_, number := getResourceInfoByType(container.Resources.Limits, device.ResourceTypeOrionCount)
	if number.Value() == 0 {
		return nil
	}
	memName, memQuantity := getResourceInfoByType(container.Resources.Limits, device.ResourceTypeOrionMem)
	if ok := memQuantity.Mul(number.Value()); !ok {
		return fmt.Errorf("orion memory resource quantity overflow")
	}
	if container.Resources.Requests == nil {
		container.Resources.Requests = corev1.ResourceList{}
	}
	if memName != "" {
		container.Resources.Requests[memName] = memQuantity
		container.Resources.Limits[memName] = memQuantity
	}
	ratioName, ratioQuantity := getResourceInfoByType(container.Resources.Limits, device.ResourceTypeOrionRatio)
	if ok := ratioQuantity.Mul(number.Value()); !ok {
		return fmt.Errorf("orion ratio resource quantity overflow")
	}
	if ratioName != "" {
		container.Resources.Requests[ratioName] = ratioQuantity
		container.Resources.Limits[ratioName] = ratioQuantity
	}
	return nil
}

func getResourceInfoByType(limits corev1.ResourceList, resourceType device.ResourceType) (corev1.ResourceName, resource.Quantity) {
	for name, quantity := range limits {
		if resourceInfo, ok := device.ResourceInfo[name]; ok && quantity.Value() > 0 {
			if resourceInfo.ResourceEnvName == "" {
				continue
			}
			if resourceInfo.ResourceType == resourceType {
				return name, quantity
			}
		}
	}
	return "", resource.Quantity{}
}

func getAliasAndGmem(resourceName, orionMetaInfoName string) (aliasName string, aliasMeta RevertMeta, gmemNum int64, err error) {
	log.Debug().Msgf("get resourceName:%s orionMetaInfoName:%s", resourceName, orionMetaInfoName)
	suffix := strings.TrimPrefix(resourceName, orionMetaInfoName)
	suffix = strings.TrimPrefix(suffix, "-")
	suffix = strings.TrimPrefix(suffix, "/")

	index := strings.LastIndex(suffix, "-")
	var aliasStr string
	if index != -1 {
		aliasStr = suffix[:index]
	} else {
		err = fmt.Errorf("invalid resource:%s:%s", aliasStr, suffix)
		return
	}

	log.Debug().Msgf("get aliasStr:%s", aliasStr)

	if meta, ok := AliasToDeviceNameMap[aliasStr]; ok {
		aliasName = aliasStr
		aliasMeta = meta
	} else {
		err = fmt.Errorf("get invalid alias name:%s", aliasStr)
		return
	}

	gmemStr := suffix[index:]
	if gmemStr[len(gmemStr)-1] != 'g' {
		err = fmt.Errorf("get invalid gmemStr:%s", gmemStr)
		return
	}
	gmemStr = strings.TrimPrefix(gmemStr, "-")
	gmemStr = strings.TrimSuffix(gmemStr, "g")
	log.Debug().Msgf("get gmemStr:%s", gmemStr)

	if gmemStr == "" {
		err = fmt.Errorf("get void gmem from limit")
		return
	}

	//gmem with format GB
	gmem, convErr := strconv.Atoi(gmemStr)
	if convErr != nil {
		err = fmt.Errorf("failed to convert gmem:%s  with err:%v", gmemStr, convErr)
		return
	}
	return aliasName, aliasMeta, int64(gmem), nil
}

const charset = "abcdefghijklmnopqrstuvwxyz0123456789"

func generatePodNameSuffix() string {
	rand.Seed(time.Now().UnixNano())
	result := make([]byte, 5)
	for i := range result {
		result[i] = charset[rand.Intn(len(charset))]
	}
	return string(result)
}

func (p *Pod) handleBaiduResourceTransform(container *corev1.Container) error {
	extraEnvs := make(map[string]corev1.EnvVar)
	var orionxCount string
	var orionxRatio string
	for _, meta := range device.DeviceMetaList {
		if meta.DeviceType == "GPU" {
			orionxCount = string(meta.OrionXCount)
			orionxRatio = string(meta.OrionXRatio)
		}
	}

	if orionxCount == "" || orionxRatio == "" {
		return fmt.Errorf("get invalid meta info")
	}

	var cgpuCount resource.Quantity
	hasCgpu := false
	// hasCgpuMemory := false
	cgpuResMap := map[v1.ResourceName]resource.Quantity{}
	for res, quantity := range container.Resources.Limits {
		if strings.HasSuffix(string(res), "cgpu") {
			if quantity.IsZero() {
				slog.Warn(fmt.Sprintf("get cpu resource:%s is zero", res))
			}
			hasCgpu = true
			cgpuResMap[res] = quantity
			cgpuCount = quantity
			// container.Resources.Limits[v1.ResourceName(orionxCount)] = quantity
			// container.Resources.Limits[v1.ResourceName(orionxRatio)] = resource.MustParse("100")
		}
		if strings.HasSuffix(string(res), "cgpu_memory") {
			// hasCgpuMemory = true
			cgpuResMap[res] = quantity
		}
	}

	if !hasCgpu {
		slog.Debug("has no cgpu resource info")
		return nil
	}
	for res, quantity := range cgpuResMap {
		if strings.HasSuffix(string(res), "cgpu") {
			delete(container.Resources.Limits, res)
			container.Resources.Limits[v1.ResourceName(orionxCount)] = quantity
			container.Resources.Limits[v1.ResourceName(orionxRatio)] = resource.MustParse("100")

			//注入配置的环境变量来控制型号
			cardName := strings.TrimPrefix(string(res), "baidu.com/")
			cardName = strings.TrimSuffix(cardName, "_cgpu")
			if m, ok := p.Resource.baiduTransform[cardName]; ok {
				for envStr, envVar := range m {
					extraEnvs[envStr] = corev1.EnvVar{
						Value: envVar,
					}
				}
			}

		}

		if strings.HasSuffix(string(res), "cgpu_memory") {
			delete(container.Resources.Limits, res)
			if cgpuCount.Value() <= 1 {
				extraEnvs["ORION_GMEM"] = corev1.EnvVar{
					Value: strconv.FormatInt(quantity.Value()*100, 10),
				}
			} else {
				gmem := (quantity.Value() / cgpuCount.Value()) * 100
				extraEnvs["ORION_GMEM"] = corev1.EnvVar{
					Value: strconv.FormatInt(gmem, 10),
				}
			}
		}

	}

	//删除request里面的资源，在原本的逻辑里面会补上orion资源的
	for res := range container.Resources.Requests {
		if strings.HasSuffix(string(res), "cgpu") {
			delete(container.Resources.Requests, res)
		}
		if strings.HasSuffix(string(res), "cgpu_memory") {
			delete(container.Resources.Requests, res)
		}
	}

	container.Env = p.mergeContainerEnv(container, extraEnvs)

	return nil
}
