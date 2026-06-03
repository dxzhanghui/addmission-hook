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

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
)

var _ = Describe("Ascend Provider", func() {
	Context("Dynamic virtualization", func() {
		It("Test correct Ascend310P templates", func() {
			var err error
			var ascend AscendResource
			ascend, err = getAscendByDynamicNpuCore("1", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir01))

			ascend, err = getAscendByDynamicNpuCore("2", map[string]string{
				AscendVNPULevel: AscendVNPULevelHigh,
			})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir02))

			ascend, err = getAscendByDynamicNpuCore("2", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir02C1))

			ascend, err = getAscendByDynamicNpuCore("4", map[string]string{
				AscendVNPUDVPP: AscendDVPPEnabledOn,
			})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir04C4Dvpp))

			ascend, err = getAscendByDynamicNpuCore("4", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir04C3))

			ascend, err = getAscendByDynamicNpuCore("4", map[string]string{
				AscendVNPULevel: AscendVNPULevelHigh,
			})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir04))

			ascend, err = getAscendByDynamicNpuCore("8", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.resourceName).Should(Equal(HuaweiNpuResourceName))
			Expect(ascend.quantity.Value()).Should(Equal(int64(1)))

			ascend, err = getAscendByDynamicNpuCore("16", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.resourceName).Should(Equal(HuaweiNpuResourceName))
			Expect(ascend.quantity.Value()).Should(Equal(int64(2)))
		})

		It("Test wrong Ascend310P templates", func() {
			var err error

			_, err = getAscendByDynamicNpuCore("3", map[string]string{})
			Expect(err).Should(HaveOccurred())

			_, err = getAscendByDynamicNpuCore("1", map[string]string{
				JobKindKey: "wrong",
			})
			Expect(err).Should(HaveOccurred())
		})

		It("Test custom ascend config", func() {
			var config = `
{
  "static_virs": {
    "huawei.com/Ascend310P": {
      "device_name": "Ascend 310P",
      "template": "",
      "ai_core": "8"
    },
    "huawei.com/Ascend310P-1c": {
      "device_name": "Ascend 310P",
      "template": "vir01",
      "ai_core": "1"
    },
    "huawei.com/Ascend310P-2c": {
      "device_name": "Ascend 310P",
      "template": "vir02",
      "ai_core": "2"
    },
    "huawei.com/Ascend310P-2c.1cpu": {
      "device_name": "Ascend 310P",
      "template": "vir02_1c",
      "ai_core": "2"
    },
    "huawei.com/Ascend310P-4c": {
      "device_name": "Ascend 310P",
      "template": "vir04",
      "ai_core": "4"
    },
    "huawei.com/Ascend310P-4c.3cpu": {
      "device_name": "Ascend 310P",
      "template": "vir04_3c",
      "ai_core": "4"
    },
    "huawei.com/Ascend310P-4c.4cpu.dvpp": {
      "device_name": "Ascend 310P",
      "template": "vir04_4c_dvpp",
      "ai_core": "4"
    },
    "huawei.com/Ascend310P-4c.3cpu.ndvpp": {
      "device_name": "Ascend 310P",
      "template": "vir04_3c_ndvpp",
      "ai_core": "4"
    },
    "huawei.com/Ascend910": {
      "device_name": "Ascend 910",
      "template": "",
      "ai_core": "32"
    },
    "huawei.com/Ascend910-2c": {
      "device_name": "Ascend 910",
      "template": "vir02",
      "ai_core": "2"
    },
    "huawei.com/Ascend910-4c": {
      "device_name": "Ascend 910",
      "template": "vir04",
      "ai_core": "4"
    },
    "huawei.com/Ascend910-8c": {
      "device_name": "Ascend 910",
      "template": "vir08",
      "ai_core": "8"
    },
    "huawei.com/Ascend910-16c": {
      "device_name": "Ascend 910",
      "template": "vir16",
      "ai_core": "16"
    },
    "huawei.com/Ascend910-5c.1cpu.8g": {
      "device_name": "Ascend 910",
      "template": "vir05_1c_8g",
      "ai_core": "5"
    },
    "huawei.com/Ascend910-5c.1cpu.16g": {
      "device_name": "Ascend 910",
      "template": "vir05_1c_16g",
      "ai_core": "5"
    },
    "huawei.com/Ascend910-6c.1cpu.16g": {
      "device_name": "Ascend 910",
      "template": "vir06_1c_16g",
      "ai_core": "6"
    },
    "huawei.com/Ascend910-10c.3cpu.16g": {
      "device_name": "Ascend 910",
      "template": "vir10_3c_16g",
      "ai_core": "10"
    },
    "huawei.com/Ascend910-10c.3cpu.16g.ndvpp": {
      "device_name": "Ascend 910",
      "template": "vir10_3c_16g_nm",
      "ai_core": "10"
    },
    "huawei.com/Ascend910-10c.3cpu.32g": {
      "device_name": "Ascend 910",
      "template": "vir10_3c_32g",
      "ai_core": "10"
    },
    "huawei.com/Ascend910-10c.4cpu.16g.dvpp": {
      "device_name": "Ascend 910",
      "template": "vir10_3c_16g_nm",
      "ai_core": "10"
    },
    "huawei.com/Ascend910-12c.3cpu.32g": {
      "device_name": "Ascend 910",
      "template": "vir12_3c_32g",
      "ai_core": "12"
    },
    "huawei.com/Ascend910-3c.1cpu.8g": {
      "device_name": "Ascend 910",
      "template": "vir03_1c_8g",
      "ai_core": "3"
    }
  },
  "dynamic_table_header": {
    "vnpu-level": [
      "low",
      "high"
    ],
    "vnpu-dvpp": [
      "null",
      "yes",
      "no"
    ],
    "ring-controller.atlas": ["ascend-310P"]
  },
  "dynamic_table_line": [
    {
      "vnpu-level": "",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^1$",
      "template": "vir01",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "low",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^2$",
      "template": "vir02_1c",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^2$",
      "template": "vir02",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "",
      "vnpu-dvpp": "yes",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^4$",
      "template": "vir04_4c_dvpp",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "",
      "vnpu-dvpp": "no",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^4$",
      "template": "vir04_3c_ndvpp",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "low",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^4$",
      "template": "vir04_3c",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "^4$",
      "template": "vir04",
      "device_name": "Ascend 310P"
    },
    {
      "vnpu-level": "",
      "vnpu-dvpp": "",
      "ring-controller.atlas": "ascend-310P",
      "numberRegexp": "310PComplete",
      "template": "",
      "device_name": "Ascend 310P"
    }
  ]
}
`

			var cc customConfig
			err := json.Unmarshal([]byte(config), &cc)
			Expect(err).Should(Succeed())

			By("Compare static virtualization templates")
			Expect(len(cc.StaticVirs)).Should(Equal(len(ascend310PStaticVirs()) + len(ascend910StaticVirs())))
			for k, resource := range ascend310PStaticVirs() {
				v, ok := cc.StaticVirs[k]
				Expect(ok).Should(BeTrue())
				Expect(resource.Template).Should(Equal(v.Template))
			}
			for k, resource := range ascend910StaticVirs() {
				v, ok := cc.StaticVirs[k]
				Expect(ok).Should(BeTrue())
				Expect(resource.Template).Should(Equal(v.Template))
			}

			By("Compare dynamic_table_header")
			Expect(len(cc.DynamicTableHeader)).Should(Equal(len(dynamicTableHeader)))
			for k, v := range cc.DynamicTableHeader {
				head, ok := dynamicTableHeader[k]
				Expect(ok).Should(BeTrue())
				Expect(len(head)).Should(Equal(len(head)))
				for i := range v {
					Expect(v[i]).Should(Equal(head[i]))
				}
			}

			By("Compare dynamic_table_line")
			Expect(len(cc.DynamicTableLine)).Should(Equal(len(ascend310PDynamicTemplates())))
			for i, m := range ascend310PDynamicTemplates() {
				Expect(m[TemplateKey]).Should(Equal(cc.DynamicTableLine[i][TemplateKey]))
			}

			By("Test new config")
			setAscendConfig(cc)
			ascend, err := getAscendByDynamicNpuCore("1", map[string]string{})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal(Vir01))

			By("Test new rule")
			cc.DynamicTableHeader[JobKindKey] = append(cc.DynamicTableHeader[JobKindKey], JobKind910Value)
			cc.DynamicTableLine = append(cc.DynamicTableLine, map[string]string{
				AscendVNPULevel: "",
				AscendVNPUDVPP:  "",
				JobKindKey:      JobKind910Value,
				NumberRegexpKey: "^3$",
				TemplateKey:     "vir03",
				DeviceNameKey:   Ascend910,
			})
			setAscendConfig(cc)
			ascend, err = getAscendByDynamicNpuCore("3", map[string]string{
				JobKindKey: JobKind910Value,
			})
			Expect(err).Should(Succeed())
			Expect(ascend.Template).Should(Equal("vir03"))
		})
	})
})
