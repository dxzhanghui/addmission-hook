package ascend

import (
	corev1 "k8s.io/api/core/v1"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg/device"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/common"
)

var _ common.Provider = (*OrionTemplate)(nil)

type OrionTemplate struct{}

func IsOrionTemplate(container *corev1.Container) bool {
	isTemplateExist := false
	for _, envVar := range container.Env {
		if envVar.Name == pkg.UserNameReplace(OrionxEnvVDeviceTemplate) {
			isTemplateExist = true
		}
	}
	for _, s := range device.ResourceInfo {
		if s.ResourceType == device.ResourceTypeOrionCount && s.DeviceType == "NPU" && isTemplateExist {
			return true
		}
	}
	return false
}

func NewOrionTemplateProvider() common.Provider {
	return &OrionTemplate{}
}

func (o OrionTemplate) PreAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (o OrionTemplate) PostAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (o OrionTemplate) IsTemplateBasedVirtualization() bool {
	return true
}
