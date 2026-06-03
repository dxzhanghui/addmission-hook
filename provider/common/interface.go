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

package common

import corev1 "k8s.io/api/core/v1"

type Provider interface {
	PreAction(container *corev1.Container, pod *corev1.Pod) error
	PostAction(container *corev1.Container, pod *corev1.Pod) error
	IsTemplateBasedVirtualization() bool
}

var _ Provider = (*DefaultProvider)(nil)

type DefaultProvider struct{}

func (d *DefaultProvider) PreAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (d *DefaultProvider) PostAction(container *corev1.Container, pod *corev1.Pod) error {
	return nil
}

func (d *DefaultProvider) IsTemplateBasedVirtualization() bool {
	return false
}

var IsMigConfigured bool
