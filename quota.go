package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sower-proxy/deferlog"
	"github.com/sower-proxy/deferlog/log"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg/device"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3/api"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
)

type Quota struct {
	SyncName  string `usage:"resource quota name, empty means name same as namespace"`
	SyncLabel string `usage:"resource quota label key, priority lower than sync name"`
	Enable    struct {
		Sync bool `usage:"enable sync quota from resource-quota to orion of namespace"`
	}
}

func validateResourceQuota(req *admissionv1.AdmissionRequest) (err error) {
	quota := &corev1.ResourceQuota{}
	start := time.Now()
	defer func() {
		deferlog.InfoWarn(err).
			Dur("took", time.Since(start)).
			Str("ns", quota.Namespace).
			Str("name", quota.Name).
			Msg("validateResourceQuota")
	}()

	log.Info().Interface("req", req).Msg("req received")
	switch req.Operation {
	case admissionv1.Create, admissionv1.Update:
		if err = json.Unmarshal(req.Object.Raw, quota); err != nil {
			return err
		}
	case admissionv1.Delete:
		if err = json.Unmarshal(req.OldObject.Raw, quota); err != nil {
			return err
		}
	default:
		return errors.New("unsupported operation")
	}

	if !conf.Quota.Enable.Sync {
		return nil
	}

	// check if the quota is the one we are interested in
	if conf.Quota.SyncName != "" {
		if conf.Quota.SyncName != quota.Name {
			return nil
		}
	} else if conf.Quota.SyncLabel != "" {
		if _, ok := quota.Labels[conf.Quota.SyncLabel]; !ok {
			return nil
		}
	} else {
		if quota.Namespace != quota.Name {
			return nil
		}
	}

	quotaCli := &orionctl.ResourceQuota{ClientID: quota.Namespace}
	// sync the quota
	switch req.Operation {
	case admissionv1.Create, admissionv1.Update:
		for _, devMeta := range device.DeviceMetaList {
			qCount, exist := quota.Spec.Hard["limits."+devMeta.OrionXCount]
			if !exist {
				qCount, exist = quota.Spec.Hard[devMeta.OrionXCount] // no scope means requests too
				if !exist {
					qCount = quota.Spec.Hard["requests."+devMeta.OrionXCount]
				}
			}
			qRatio, exist := quota.Spec.Hard["limits."+devMeta.OrionXRatio]
			if !exist {
				qRatio, exist = quota.Spec.Hard[devMeta.OrionXRatio]
				if !exist {
					qRatio = quota.Spec.Hard["requests."+devMeta.OrionXRatio]
				}
			}
			if exist && devMeta.RatioUnit <= 0 {
				return fmt.Errorf("ratio quota for device %s is specified,but ratioUnit is not specified, please specify ratioUnit first", devMeta.DeviceType)
			}
			qMemory, exist := quota.Spec.Hard["limits."+devMeta.OrionXMem]
			if !exist {
				qMemory, exist = quota.Spec.Hard[devMeta.OrionXMem]
				if !exist {
					qMemory = quota.Spec.Hard["requests."+devMeta.OrionXMem]
				}
			}
			if exist && devMeta.GmemUnit <= 0 {
				return fmt.Errorf("gmem quota for device %s is specified,but gmemUnit is not specified, please specify gmemUnit first", devMeta.DeviceType)
			}

			err := quotaCli.SetQuota(&api.ClientQuota{
				DeviceType:   devMeta.DeviceType,
				VDeviceNum:   qCount.Value(),
				VDeviceRatio: qRatio.Value() * int64(devMeta.RatioUnit),
				VDeviceMem:   qMemory.Value() * int64(devMeta.GmemUnit), // default unit MiB
			})
			if err != nil {
				return err
			}
		}
		return nil

	case admissionv1.Delete:
		return quotaCli.DelByClient()
	default:
		return errors.New("unsupported operation")
	}
}
