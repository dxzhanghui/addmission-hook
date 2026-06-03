/*
Copyright 2024 BaiLian.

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

package mig

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg/device"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/common"
)

var _ common.Provider = (*MigProvider)(nil)

type MigProvider struct{}

var staticTemplates = map[string]MigResource{}

var nativeResourceName corev1.ResourceName

func IsMigResource(limits corev1.ResourceList) bool {
	if len(staticTemplates) == 0 {
		for name := range limits {
			if strings.Index(string(name), NvidiaMigResourceNamePrefix) == 0 {
				return true
			}
		}
		return false
	}
	for s := range staticTemplates {
		for name := range limits {
			if string(name) == s {
				return true
			}
		}
	}
	return false
}

func NewMigProvider() common.Provider {
	for name, s := range device.ResourceInfo {
		if s.ResourceType == device.ResourceTypeNative && s.DeviceType == "GPU" {
			nativeResourceName = name
		}
	}

	return &MigProvider{}
}

func (m *MigProvider) PreAction(container *corev1.Container, pod *corev1.Pod) error {
	var template string
	migLimits := make(corev1.ResourceList)
	if len(staticTemplates) == 0 {
		for name, quantity := range container.Resources.Limits {
			found, err := regexp.MatchString(NvidiaMigResourceRegexp, string(name))
			if err != nil {
				slog.Warn(fmt.Sprintf("failed to match mig resource: %v", err), "resource", name)
				continue
			}
			if found {
				template = strings.TrimPrefix(string(name), NvidiaMigResourceNamePrefix)
				migLimits[name] = quantity
			} else {
				slog.Warn(fmt.Sprintf("mig resource limits %s not found", quantity.String()), "resource", name)
			}
		}
	} else {
		for s, migResource := range staticTemplates {
			for name, quantity := range container.Resources.Limits {
				if s == string(name) {
					template = migResource.Template
					migLimits[name] = quantity
				}
			}
		}
	}
	if len(migLimits) > 1 {
		return fmt.Errorf("more than one mig resource found in limits")
	}
	if template == "" {
		slog.Warn("failed to match mig resource: no template found", "resources", container.Resources.Limits)
		return nil
	}
	setContainerEnvByMigResource(container, template, migLimits)
	return nil
}

func (m *MigProvider) PostAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (m *MigProvider) IsTemplateBasedVirtualization() bool {
	return true
}

func setContainerEnvByMigResource(container *corev1.Container, template string, resources corev1.ResourceList) {
	container.Env = append(container.Env, []corev1.EnvVar{
		{
			Name:  pkg.UserNameReplace("ORION_VDEVICE_TEMPLATE"),
			Value: template,
		},
	}...)
	if !common.IsMigConfigured {
		for name, quantity := range resources {
			delete(container.Resources.Limits, name)
			delete(container.Resources.Requests, name)
			container.Resources.Limits[nativeResourceName] = quantity
			if container.Resources.Requests == nil {
				container.Resources.Requests = corev1.ResourceList{}
			}
			container.Resources.Requests[nativeResourceName] = quantity
		}
	}
}

func init() {
	var config customConfig
	if _, err := os.Stat(ConfigFilePath); err != nil {
		slog.Warn(fmt.Sprintf("get device meta file err: %v, using default config", err), "path", ConfigFilePath)
		return
	}
	byteConf, err := os.ReadFile(ConfigFilePath)
	if err != nil {
		slog.Warn(fmt.Sprintf("failed to read device meta path： %v ,using default config", err), "path", ConfigFilePath)
		return
	}
	err = json.Unmarshal(byteConf, &config)
	if err != nil {
		slog.Warn(fmt.Sprintf("failed to unmarshal device meta path： %v ,using default config", err), "path", ConfigFilePath)
		return
	}
	staticTemplates = config.StaticTemplates
}
