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

package provider

import (
	"github.com/sower-proxy/deferlog/log"
	corev1 "k8s.io/api/core/v1"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/ascend"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/common"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/provider/mig"
)

// func NewDeviceProvider(limits corev1.ResourceList, deviceList []string) common.Provider {
func NewDeviceProvider(container *corev1.Container, deviceList []string) common.Provider {
	if container.Resources.Limits == nil {
		return &common.DefaultProvider{}
	}

	log.Debug().Msgf("get deviceList:%v", deviceList)
	if ascend.IsAscendResource(container.Resources.Limits, deviceList) {
		log.Debug().Msg("is orion ascend resource")
		return ascend.NewAscendProvider()
	}
	if ascend.IsOrionTemplate(container) {
		return ascend.NewOrionTemplateProvider()
	}
	if mig.IsMigResource(container.Resources.Limits) {
		return mig.NewMigProvider()
	}
	return &common.DefaultProvider{}
}
