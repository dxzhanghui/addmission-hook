package device

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/sower-proxy/deferlog/log"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/common"
	v1 "k8s.io/api/core/v1"
)

const deviceMetaPath = "/etc/orion/orion-admission-hooks/device.json"

type ResourceType string

const (
	ResourceTypeNative     ResourceType = "native-count"
	ResourceTypeOrionCount ResourceType = "count"
	ResourceTypeOrionRatio ResourceType = "ratio"
	ResourceTypeOrionMem   ResourceType = "mem"
)

/*
*

		define devices that exposed by orion-controller,e.g.:
	     [
			  {
				 device_type:"GPU",
				 native_count: "nvidia.com/gpu",
				 orionx_count: "virtaitech.com/gpu",
				 orionx_mem: "virtaitech.com/gmem",
				 orionx_ratio: "virtaitech.com/ratio"
			  },
			  {
				 device_type:"MLU",
				 native_count: "cambricon.com/mlu",
				 orionx_count: "virtaitech.com/mlu",
				 orionx_mem: "virtaitech.com/mlu-mem",
				 orionx_ratio: "virtaitech.com/mlu-ratio"
			  },
			  {
				 device_type:"DCU",
				 native_count: "amd.com/gpu",
				 orionx_count: "virtaitech.com/dcu",
				 orionx_mem: "virtaitech.com/dcu-mem",
				 orionx_ratio: "virtaitech.com/dcu-ratio"
			  }

		]
*/
type DeviceMeta struct {
	DeviceType  string          `json:"device_type"`
	NativeCount v1.ResourceName `json:"native_count"`
	OrionXCount v1.ResourceName `json:"orionx_count"`
	OrionXMem   v1.ResourceName `json:"orionx_mem"`
	OrionXRatio v1.ResourceName `json:"orionx_ratio"`
	GmemUnit    int             `json:"gmem_unit"`
	RatioUnit   int             `json:"ratio_unit"`
}

var DeviceMetaList []DeviceMeta

/*
*

			map resource name to device info，eg:
	        nvidia.com/gpu      ->  GPU,native-count,""
		    virtaitech.com/gpu  ->  GPU,count,ORION_VGPU
		    virtaitech.com/gmem  ->  GPU,mem,ORION_GMEM
		    virtaitech.com/ratio  ->  GPU,ratio,ORION_RATIO
*/
var ResourceInfo map[v1.ResourceName]struct {
	DeviceType        string
	ResourceType      ResourceType
	ResourceEnvName   string
	ResourceGmemUnit  int
	ResourceRatioUnit int
}

func getDeviceMetaConf() []DeviceMeta {
	defaultMeta := []DeviceMeta{
		{
			DeviceType:  "GPU",
			NativeCount: "nvidia.com/gpu",
			OrionXCount: "virtaitech.com/gpu",
			OrionXMem:   "virtaitech.com/gmem",
			OrionXRatio: "virtaitech.com/ratio",
			GmemUnit:    1024,
			RatioUnit:   1,
		},
	}
	if _, err := os.Stat(deviceMetaPath); err != nil {
		log.Info().Err(err).Msg("Get devicemeta file err,using default config")
		return defaultMeta
	}
	byteConf, err := os.ReadFile(deviceMetaPath) // filename is the JSON file to read
	log.InfoFatal(err).Msg("read device meta")
	var deviceMetas []DeviceMeta
	err = json.Unmarshal(byteConf, &deviceMetas)
	log.InfoFatal(err).Msg("unmarshal device meta")

	common.IsMigConfigured = false
	for _, meta := range deviceMetas {
		if meta.DeviceType == "GPU" && strings.HasPrefix(string(meta.NativeCount), "nvidia.com/mig-") {
			common.IsMigConfigured = true
			break
		}
	}
	log.Debug().Msgf("isMigConfigured:%v", common.IsMigConfigured)
	return deviceMetas
}
func InitDeviceMetaType() {
	DeviceMetaList = getDeviceMetaConf()
	ResourceInfo = make(map[v1.ResourceName]struct {
		DeviceType        string
		ResourceType      ResourceType
		ResourceEnvName   string
		ResourceGmemUnit  int
		ResourceRatioUnit int
	}, len(DeviceMetaList))
	for _, meta := range DeviceMetaList {
		ResourceInfo[meta.NativeCount] = struct {
			DeviceType        string
			ResourceType      ResourceType
			ResourceEnvName   string
			ResourceGmemUnit  int
			ResourceRatioUnit int
		}{DeviceType: meta.DeviceType, ResourceType: ResourceTypeNative, ResourceEnvName: ""}
		ResourceInfo[meta.OrionXCount] = struct {
			DeviceType        string
			ResourceType      ResourceType
			ResourceEnvName   string
			ResourceGmemUnit  int
			ResourceRatioUnit int
		}{DeviceType: meta.DeviceType, ResourceType: ResourceTypeOrionCount, ResourceEnvName: "ORION_VGPU"}
		ResourceInfo[meta.OrionXMem] = struct {
			DeviceType        string
			ResourceType      ResourceType
			ResourceEnvName   string
			ResourceGmemUnit  int
			ResourceRatioUnit int
		}{DeviceType: meta.DeviceType, ResourceType: ResourceTypeOrionMem, ResourceEnvName: "ORION_GMEM", ResourceGmemUnit: meta.GmemUnit}
		ResourceInfo[meta.OrionXRatio] = struct {
			DeviceType        string
			ResourceType      ResourceType
			ResourceEnvName   string
			ResourceGmemUnit  int
			ResourceRatioUnit int
		}{DeviceType: meta.DeviceType, ResourceType: ResourceTypeOrionRatio, ResourceEnvName: "ORION_RATIO", ResourceRatioUnit: meta.RatioUnit}
	}
}
