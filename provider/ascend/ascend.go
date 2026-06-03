/*
Copyright 2023 BaiLian.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package ascend

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/common"
)

var _ common.Provider = (*AscendProvider)(nil)

type AscendProvider struct{}

func IsAscendResource(limits corev1.ResourceList, deviceList []string) bool {
	npuDefined := false
	for _, deviceType := range deviceList {
		if deviceType == "NPU" {
			npuDefined = true
		}
	}
	if !npuDefined {
		return false
	}
	for name := range limits {
		if strings.Index(string(name), ResourceNamePrefix) == 0 {
			return true
		}
	}
	return false
}

func NewAscendProvider() common.Provider {
	return &AscendProvider{}
}

func (a *AscendProvider) PreAction(container *corev1.Container, pod *corev1.Pod) error {
	limits := container.Resources.Limits
	ascendLimits := getAscendLimits(limits)
	if len(ascendLimits) > 1 {
		//one container multiple device type,currently not supported
		return fmt.Errorf("more than one ascend device types are specified by container %v", ascendLimits)
	}
	if len(ascendLimits) == 0 {
		return nil
	}

	var ascendResource AscendResource
	resourceName := ascendLimits[0]

	quantity := limits[resourceName]
	if isDynamicSplitResource(resourceName) {
		var err error
		ascendResource, err = getAscendByDynamicNpuCore(quantity.String(), pod.Labels)
		if err != nil {
			return fmt.Errorf("failed to parse %s: %w", ResourceNamePrefix+AiCoreResourceName, err)
		}
	} else {
		ascendResource = staticVirs[string(resourceName)]
		if isStaticVNPU(resourceName) {
			ascendResource.resourceName = pkg.VirtaitechReplace(OrionxNpuResourceName)
			ascendResource.quantity = quantity
		} else {
			ascendResource.resourceName = HuaweiNpuResourceName
			ascendResource.quantity = quantity
		}
	}

	if err := setContainerEnvByAscendResource(ascendResource, container, resourceName); err != nil {
		return fmt.Errorf("failed to set container envs: %w", err)
	}
	return nil
}

func (a *AscendProvider) PostAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (a *AscendProvider) IsTemplateBasedVirtualization() bool {
	return true
}

func getAscendLimits(limits corev1.ResourceList) []corev1.ResourceName {
	var res []corev1.ResourceName
	for name := range limits {
		if strings.Index(string(name), ResourceNamePrefix) == 0 {
			if isDynamicSplitResource(name) {
				res = append(res, name)
			} else if _, ok := staticVirs[string(name)]; ok {
				res = append(res, name)
			}
		}
	}
	return res
}

func isDynamicSplitResource(name corev1.ResourceName) bool {
	return name == ResourceNamePrefix+AiCoreResourceName
}

func getAscendByDynamicNpuCore(npuCore string, labels map[string]string) (AscendResource, error) {
	if labels == nil {
		labels = map[string]string{}
	}
skipLine:
	for _, line := range dynamicTableLine {
	continueMatching:
		for k, values := range dynamicTableHeader {
			labelVal, ok := labels[k]
			if !ok {
				// 第1个元素为默认值
				labelVal = values[0]
			}
			for _, value := range values {
				if line[k] == "" || (value == labelVal && line[k] == value) {
					continue continueMatching
				}
			}
			continue skipLine
		}
		if regeFunc, ok := dynamicRegexpTemplates[line[NumberRegexpKey]]; ok {
			ascendResource, matched := regeFunc(npuCore)
			if matched {
				ascendResource.DeviceName = line[DeviceNameKey]
				ascendResource.Template = line[TemplateKey]
				ascendResource.AiCore = npuCore
				return ascendResource, nil
			}
		}
		rege, err := regexp.Compile(line[NumberRegexpKey])
		if err != nil {
			return AscendResource{}, fmt.Errorf("parse numberRegexp error: %w, value: %s", err, line[NumberRegexpKey])
		}
		if rege.Match([]byte(npuCore)) {
			return AscendResource{
				DeviceName:   line[DeviceNameKey],
				Template:     line[TemplateKey],
				AiCore:       npuCore,
				resourceName: pkg.VirtaitechReplace(OrionxNpuResourceName),
				quantity:     resource.MustParse("1"),
			}, nil
		}
	}
	return AscendResource{}, fmt.Errorf("not matched: %s", npuCore)
}

func setContainerEnvByAscendResource(ascendResource AscendResource, container *corev1.Container, resourceName corev1.ResourceName) error {
	envs := []corev1.EnvVar{
		{
			Name:  pkg.UserNameReplace(OrionxEnvDeviceName),
			Value: ascendResource.DeviceName,
		},
		{
			Name:  pkg.UserNameReplace(OrionxEnvVDeviceTemplate),
			Value: ascendResource.Template,
		},
		{
			Name:  pkg.UserNameReplace(OrionxEnvVDeviceAiCore),
			Value: ascendResource.AiCore,
		},
		{
			Name:  pkg.UserNameReplace(OrionxEnvVGPU),
			Value: ascendResource.quantity.String(),
		},
	}
	container.Env = append(container.Env, envs...)

	newLimits := make(corev1.ResourceList)
	for name, quantity := range container.Resources.Limits {
		if name == resourceName {
			continue
		}
		newLimits[name] = quantity
	}
	newLimits[corev1.ResourceName(ascendResource.resourceName)] = ascendResource.quantity
	container.Resources.Limits = newLimits

	newRequest := make(corev1.ResourceList)
	for name, quantity := range container.Resources.Requests {
		if name == resourceName {
			continue
		}
		newRequest[name] = quantity
	}
	newRequest[corev1.ResourceName(ascendResource.resourceName)] = ascendResource.quantity
	container.Resources.Requests = newRequest

	return nil
}

type AscendResource struct {
	DeviceName string `json:"device_name"`
	Template   string `json:"template"`
	AiCore     string `json:"ai_core"`

	resourceName string
	quantity     resource.Quantity
}

var staticVirs = map[string]AscendResource{}

var dynamicTableHeader = map[string][]string{
	AscendVNPULevel: {AscendVNPULevelLow, AscendVNPULevelHigh},
	AscendVNPUDVPP:  {AscendDVPPEnabledNull, AscendDVPPEnabledOn, AscendDVPPEnabledOff},
	JobKindKey:      {JobKind310PValue},
}

var dynamicTableLine []map[string]string

type dynamicRegexpTemplate func(s string) (AscendResource, bool)

var dynamicRegexpTemplates = map[string]dynamicRegexpTemplate{}

type customConfig struct {
	StaticVirs         map[string]AscendResource `json:"static_virs"`
	DynamicTableHeader map[string][]string       `json:"dynamic_table_header"`
	DynamicTableLine   []map[string]string       `json:"dynamic_table_line"`
}

func init() {
	cc := getCustomMetaConfig()
	setAscendConfig(cc)
}

func setAscendConfig(cc customConfig) {
	if cc.StaticVirs != nil {
		staticVirs = cc.StaticVirs
	} else {
		// default static virtualization templates
		for name, ascend := range ascend310PStaticVirs() {
			staticVirs[name] = ascend
		}
		for name, ascend := range ascend910StaticVirs() {
			staticVirs[name] = ascend
		}
	}

	if cc.DynamicTableHeader != nil {
		dynamicTableHeader = cc.DynamicTableHeader
	}
	if len(cc.DynamicTableLine) > 0 {
		dynamicTableLine = cc.DynamicTableLine
	} else {
		// default dynamic virtualization templates
		dynamicTableLine = append(dynamicTableLine, ascend310PDynamicTemplates()...)
	}
	dynamicRegexpTemplates[DynamicRegexpTemplate310PCompleteNpuName] = ascend310PRegexpTemplate
}

func getCustomMetaConfig() customConfig {
	var config customConfig
	if _, err := os.Stat(ConfigFilePath); err != nil {
		slog.Warn(fmt.Sprintf("get devicemeta file err： %v ,using default config", err), "path", ConfigFilePath)
		return config
	}
	byteConf, err := os.ReadFile(ConfigFilePath)
	if err != nil {
		slog.Warn(fmt.Sprintf("failed to read device meta path： %v ,using default config", err), "path", ConfigFilePath)
		return config
	}
	err = json.Unmarshal(byteConf, &config)
	if err != nil {
		slog.Warn(fmt.Sprintf("failed to unmarshal device meta path： %v ,using default config", err), "path", ConfigFilePath)
		return customConfig{}
	}
	return config
}

func ascend310PStaticVirs() map[string]AscendResource {
	return map[string]AscendResource{
		HuaweiAscend310P: {
			DeviceName: Ascend310PDeviceName,
			Template:   "",
			AiCore:     "8",
		},
		ResourceNamePrefix + Ascend310Pc1: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir01,
			AiCore:     "1",
		},
		ResourceNamePrefix + Ascend310Pc2: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir02,
			AiCore:     "2",
		},
		ResourceNamePrefix + Ascend310Pc2Cpu1: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir02C1,
			AiCore:     "2",
		},
		ResourceNamePrefix + Ascend310Pc4: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir04,
			AiCore:     "4",
		},
		ResourceNamePrefix + Ascend310Pc4Cpu3: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir04C3,
			AiCore:     "4",
		},
		ResourceNamePrefix + Ascend310Pc4Cpu4Dvpp: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir04C4Dvpp,
			AiCore:     "4",
		},
		ResourceNamePrefix + Ascend310Pc4Cpu3Ndvpp: {
			DeviceName: Ascend310PDeviceName,
			Template:   Vir04C3Ndvpp,
			AiCore:     "4",
		},
	}
}

func ascend910StaticVirs() map[string]AscendResource {
	return map[string]AscendResource{
		HuaweiAscend910: {
			DeviceName: Ascend910DeviceName,
			Template:   "",
			AiCore:     "32",
		},
		ResourceNamePrefix + Ascend910c2: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir02,
			AiCore:     "2",
		},
		ResourceNamePrefix + Ascend910c4: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir04,
			AiCore:     "4",
		},
		ResourceNamePrefix + Ascend910c8: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir08,
			AiCore:     "8",
		},
		ResourceNamePrefix + Ascend910c16: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir16,
			AiCore:     "16",
		},
		ResourceNamePrefix + Ascend910c5Cpu1Gb8: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir05C1G8,
			AiCore:     "5",
		},
		ResourceNamePrefix + Ascend910c5Cpu1Gb16: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir05C1G16,
			AiCore:     "5",
		},
		ResourceNamePrefix + Ascend910c6Cpu1Gb16: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir06C1G16,
			AiCore:     "6",
		},
		ResourceNamePrefix + Ascend910c10Cpu3Gb16: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir10C3G16,
			AiCore:     "10",
		},
		ResourceNamePrefix + Ascend910c10Cpu3Gb16Ndvpp: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir10C3G16NM,
			AiCore:     "10",
		},
		ResourceNamePrefix + Ascend910c10Cpu3Gb32: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir10C3G32,
			AiCore:     "10",
		},
		ResourceNamePrefix + Ascend910c10Cpu4Gb16Dvpp: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir10C3G16NM,
			AiCore:     "10",
		},
		ResourceNamePrefix + Ascend910c12Cpu3Gb32: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir12C3G32,
			AiCore:     "12",
		},
		ResourceNamePrefix + Ascend910c3Cpu1Gb8: {
			DeviceName: Ascend910DeviceName,
			Template:   Vir03C1G8,
			AiCore:     "3",
		},
	}
}

func isStaticVNPU(name corev1.ResourceName) bool {
	return strings.Index(string(name), "-") > 0
}

func ascend310PDynamicTemplates() []map[string]string {
	return []map[string]string{
		// 1
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt1,
			TemplateKey:     Vir01,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		// 2
		{
			AscendVNPULevel: AscendVNPULevelLow,
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt2,
			TemplateKey:     Vir02C1,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt2,
			TemplateKey:     Vir02,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		// 4
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  AscendDVPPEnabledOn,
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt4,
			TemplateKey:     Vir04C4Dvpp,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  AscendDVPPEnabledOff,
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt4,
			TemplateKey:     Vir04C3Ndvpp,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		{
			AscendVNPULevel: AscendVNPULevelLow,
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt4,
			TemplateKey:     Vir04C3,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpMatchInt4,
			TemplateKey:     Vir04,
			DeviceNameKey:   Ascend310PDeviceName,
		},
		{
			AscendVNPULevel: "",
			AscendVNPUDVPP:  "",
			JobKindKey:      JobKind310PValue,
			NumberRegexpKey: DynamicRegexpTemplate310PCompleteNpuName,
			TemplateKey:     "",
			DeviceNameKey:   Ascend310PDeviceName,
		},
	}
}

func ascend310PRegexpTemplate(s string) (AscendResource, bool) {
	i, err := strconv.Atoi(s)
	if err != nil {
		// TODO log message?
		return AscendResource{}, false
	}
	if i < 8 {
		return AscendResource{}, false
	}
	n := i % 8
	if n > 0 {
		return AscendResource{}, false
	}
	return AscendResource{
		resourceName: HuaweiNpuResourceName,
		quantity:     resource.MustParse(fmt.Sprintf("%d", i/8)),
	}, true
}
