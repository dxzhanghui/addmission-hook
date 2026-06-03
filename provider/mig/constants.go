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

import "k8s.io/apimachinery/pkg/api/resource"

const ConfigFilePath = "/etc/orion/orion-admission-hooks/mig_config.json"

type customConfig struct {
	StaticTemplates map[string]MigResource `json:"static_templates"`
}

type MigResource struct {
	DeviceName string `json:"device_name"`
	Template   string `json:"template"`

	resourceName string
	quantity     resource.Quantity
}

const (
	NvidiaMigResourceNamePrefix = "nvidia.com/mig-"
	NvidiaMigResourceRegexp     = "^" + NvidiaMigResourceNamePrefix + "[0-9]*g.[0-9]*gb$"
)
