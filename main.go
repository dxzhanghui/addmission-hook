package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cristalhq/aconfig"
	"github.com/cristalhq/aconfig/aconfigyaml"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	metrics "github.com/slok/go-http-metrics/metrics/prometheus"
	"github.com/slok/go-http-metrics/middleware"
	"github.com/slok/go-http-metrics/middleware/std"
	"github.com/sower-proxy/deferlog/log"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3/api"
	"gomodules.xyz/jsonpatch/v3"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/k8s-admission-webhooks/pkg/device"
)

var (
	version              = "v3.1.2" // should be override by build tools
	date, branch, commit string
)

var (
	// https://kubernetes.io/docs/tasks/tls/managing-tls-in-a-cluster/#create-a-certificate-signing-request
	conf = struct {
		Addr string `default:":443" required:"true" usage:"listen on address"`
		TLS  struct {
			CertFile string `required:"true" default:"/etc/certs/tls.crt" usage:"certificate file"`
			KeyFile  string `required:"true" default:"/etc/certs/tls.key" usage:"key file"`
		}

		MetricsAddr string `default:":8080" required:"true" usage:"The address the metric endpoint binds to."`

		Orion struct {
			Controller      string `default:"orionx-controller.orionx:9123" required:"true"`
			ControllerToken string
			GmemUnit        uint `default:"1" usage:"gpu memory unit"`
			ResourceReserve bool `default:"false" usage:"if reseve orion resource limits and request in no reserved mode"`
		}

		Pod   *Pod
		Quota *Quota

		Label struct {
			Sync       bool     `default:"false" usage:"controls whether node labels are synchronized to the controller."`
			FilterList []string `default:"" usage:"determine which lables can be synchronized"`
		}
	}{}
)

const (
	// deviceMetaPath = "/etc/orion/orion-admission-hooks/device.json"
	aliasMetaPath = "/etc/orion/orion-admission-hooks/alias.json"
)

type AliasMeta struct {
	Alias   string   `json:"alias"`
	Gmem    []string `json:"gmem"`
	GmemNum []int64
}

var DeviceNameToAliasMap map[string]AliasMeta

type RevertMeta struct {
	DeviceName string
	Gmem       []string
	GmemNum    []int64
}

var AliasToDeviceNameMap map[string]RevertMeta
var LableFilterMap map[string]struct{}

func init() {
	err := aconfig.LoaderFor(&conf, aconfig.Config{
		AllowUnknownFields: true,
		FileFlag:           "f",
		FileDecoders: map[string]aconfig.FileDecoder{
			".yaml": aconfigyaml.New(),
			".yml":  aconfigyaml.New(),
		},
	}).Load()
	if err == nil {
		err = conf.Pod.Valid()
	}
	device.InitDeviceMetaType()
	initDeviceNameAndAliasMap()

	log.InfoFatal(err).
		Str("version", version).
		Str("date", date).
		Str("branch", branch).
		Str("commit", commit).
		Interface("conf", conf).
		Strs("gpu_res", []string{orionctl.ResCount, orionctl.ResRatio, orionctl.ResMemory, orionctl.ResNvidia}).
		Msg("start")

	if err := pkg.SetLogger(); err != nil {
		fmt.Printf("set logger error: %s", err)
		os.Exit(1)
	}

	// 获取所有节点信息
	log.Debug().Msgf("get lable sync switch:%v", conf.Label.Sync)
	log.Debug().Msgf("get lable sync filter list:%v", conf.Label.FilterList)
	LableFilterMap = make(map[string]struct{})
	for _, k := range conf.Label.FilterList {
		// slog.Info(fmt.Sprintf("k:%s", k))
		LableFilterMap[k] = struct{}{}
	}
	slog.Info(fmt.Sprintf("get lable filter map:%v", LableFilterMap))
}

// 加载卡名称到卡别名的映射关系
// 以及建立卡名称别名到卡名称的映射关系
func initDeviceNameAndAliasMap() {
	// if len(DeviceNameToAliasMap) > 0 {
	// 	return
	// }

	DeviceNameToAliasMap = make(map[string]AliasMeta)
	AliasToDeviceNameMap = make(map[string]RevertMeta)

	if _, err := os.Stat(aliasMetaPath); err != nil {
		log.Err(err).Msgf("get alias meta path:%s failed", aliasMetaPath)
		return
	}

	byteConf, err := os.ReadFile(aliasMetaPath)
	log.InfoFatal(err).Msgf("read %s ", aliasMetaPath)

	err = json.Unmarshal(byteConf, &DeviceNameToAliasMap)
	log.InfoFatal(err).Msgf("Unmarshal %s", aliasMetaPath)

	for deviceName, meta := range DeviceNameToAliasMap {
		for _, memStr := range meta.Gmem {
			memStr = strings.TrimSuffix(strings.ToLower(memStr), "g")
			gb, err := strconv.Atoi(memStr)
			if err != nil {
				slog.Error(fmt.Sprintf("Convert :%s failed with err:%v", memStr, err))
				os.Exit(1)
			}

			meta.GmemNum = append(meta.GmemNum, int64(gb))
		}
		DeviceNameToAliasMap[deviceName] = meta

		revertMeta := RevertMeta{}
		aliasName := meta.Alias
		if aliasName == "" {
			log.Fatal().Msgf("device:%s has no alias name", deviceName)
		}
		revertMeta.DeviceName = deviceName
		revertMeta.Gmem = meta.Gmem
		revertMeta.GmemNum = meta.GmemNum
		AliasToDeviceNameMap[aliasName] = revertMeta
	}

	log.Debug().Msgf("get DeviceNameToAliasMap: %v", DeviceNameToAliasMap)
	log.Debug().Msgf("get AliasToDeviceNameMap: %v", AliasToDeviceNameMap)
}

func main() {
	// After this component is registered in Kubernetes, all Pod creation events
	// may be passed here for admission review. When the current component depends
	// on other systems, there will be cascading dependencies, which will eventually
	// lead to a large number of exceptions that  Pods cannot be created.
	// Therefore, Here, the service registration is adjusted to the mechanism
	// of automatic retry + heartbeat
	go serviceRegistrationWithRetry(func() (err error) {
		err = orionctl.InitControllerAddr(conf.Orion.Controller, conf.Orion.ControllerToken,
			&api.OrionXServiceDto{
				HostIP:            os.Getenv("ORION_HOST_IP"),
				ServiceName:       "orionx_k8s_admission_webhooks",
				ServerIndependent: true,
				Singleton:         false,
				Components: []*api.OrionXServiceComponentDto{{
					Name:    "orionx_k8s_admission_webhooks",
					Version: version,
				}},
			})
		log.Err(err).
			Str("orion-addr", orionctl.OrionAddr.String()).
			Str("orion-controller-token", conf.Orion.ControllerToken).
			Msg("connect orion controller")
		return
	})

	mux := http.NewServeMux()
	if val, exist := os.LookupEnv("DEBUG"); exist {
		if debug, err := strconv.ParseBool(val); err == nil && debug {
			mux.HandleFunc("/debug/pprof/", pprof.Index)
			mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
			mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
			mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
			mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		}
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		w.Write([]byte("Welcome to orionx-admission-webhooks!\n"))
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, req *http.Request) {
		// 返回 400 以上的状态码可以让 Pod 重启
		// 对外部组件无依赖，因此这里没有别的检查逻辑
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, req *http.Request) {
		_, err := orionctl.GetAppSummary()
		if err != nil {
			// 返回 400 以上的状态码，可以从 service 中摘掉 endpoint
			w.WriteHeader(http.StatusExpectationFailed)
			w.Write([]byte("read orion-controller summary failed, err: " + err.Error()))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
	mux.Handle("/admission/pod/mutate", (&Mutator{
		Mutate:    conf.Pod.Mutate,
		patchType: admissionv1.PatchTypeJSONPatch,
	}))
	mux.Handle("/admission/resource-quota/validate", (&Validator{
		Validate: validateResourceQuota,
	}))

	mux.HandleFunc("/debug", func(w http.ResponseWriter, req *http.Request) {
		fmt.Printf("DeviceMetaList:%v\n", device.DeviceMetaList)
		fmt.Printf("ResourceInfo:%v\n", device.ResourceInfo)
		fmt.Printf("DeviceList:%v\n", getConfDeviceTypeList())
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	mdlw := middleware.New(middleware.Config{
		Recorder: metrics.NewRecorder(metrics.Config{}),
	})

	metricsSrv := &http.Server{
		Addr:    conf.MetricsAddr,
		Handler: promhttp.Handler(),
	}
	go func() {
		log.Info().Msgf("serving metrics at: %s", conf.MetricsAddr)
		if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error().Err(err).Msg("serving metrics failed")
		}
	}()

	bizSrv := &http.Server{
		Addr:    conf.Addr,
		Handler: std.Handler("", mdlw, mux),
	}
	go func() {
		log.Info().Msgf("serving business at: %s", conf.Addr)
		if err := bizSrv.ListenAndServeTLS(
			conf.TLS.CertFile,
			conf.TLS.KeyFile,
		); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Msg("serving business failed")
		}
	}()

	if conf.Label.Sync {
		err := DoLabelsSync()
		if err != nil {
			log.Error().Msgf("do labels sync task failed with error:%v", err)
		}
	}

	sigC := make(chan os.Signal, 1)
	signal.Notify(sigC, syscall.SIGTERM, syscall.SIGINT)
	var wg sync.WaitGroup
	for sig := range sigC {
		log.Info().Msgf("%s signal received", sig)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := shutdown(bizSrv); err != nil {
				log.Error().Err(err).Msg("shutting down business server failed")
			} else {
				log.Info().Msg("shutting down business server success")
			}
		}()
		go func() {
			defer wg.Done()
			if err := shutdown(metricsSrv); err != nil {
				log.Error().Err(err).Msg("shutting down metrics server failed")
			} else {
				log.Info().Msg("shutting down metrics server success")
			}
		}()
		wg.Wait()
		log.Info().Msg("all server has been successfully shutdown")
		return
	}
}

func shutdown(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
	defer cancel()
	return srv.Shutdown(ctx)
}

func serviceRegistrationWithRetry(fn func() error) {
	if err := fn(); err == nil {
		return
	}

	ticker := time.NewTicker(time.Second * 10)
	for range ticker.C {
		if err := fn(); err == nil {
			return
		}
	}
}

type Validator struct {
	Validate func(*admissionv1.AdmissionRequest) error
}

func (v *Validator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	review := admissionv1.AdmissionReview{}
	if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
		log.Warn().Err(err).Msg("decode admission review")
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	review.Response = &admissionv1.AdmissionResponse{
		UID: review.Request.UID,
	}

	defer func() {
		review.Request = nil
		err := json.NewEncoder(w).Encode(review)
		log.DebugWarn(err).Msg("encode admission review")
	}()

	if err := v.Validate(review.Request); err != nil {
		review.Response.Warnings = append(review.Response.Warnings, err.Error())
		return
	}

	review.Response.Allowed = true
}

type Mutator struct {
	Mutate    func(*admissionv1.AdmissionRequest) (_ interface{}, mutate bool, reason metav1.StatusReason, err error)
	patchType admissionv1.PatchType
}

func (m *Mutator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	review := admissionv1.AdmissionReview{}
	if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
		log.Warn().Err(err).Msg("decode admission review")
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	review.Response = &admissionv1.AdmissionResponse{
		UID: review.Request.UID,
	}

	defer func() {
		review.Request = nil
		err := json.NewEncoder(w).Encode(review)
		log.DebugWarn(err).Msg("encode admission review")
	}()

	mutatedObj, mutate, reason, err := m.Mutate(review.Request)
	if err != nil {
		review.Response.Warnings = append(review.Response.Warnings, err.Error())
		review.Response.Result = &metav1.Status{
			Reason: reason,
		}
		return
	}

	review.Response.Allowed = true
	if !mutate {
		return
	}

	mutatedData, err := json.Marshal(mutatedObj)
	if err != nil {
		review.Response.Warnings = append(review.Response.Warnings, err.Error())
		return
	}

	ops, err := jsonpatch.CreatePatch(review.Request.Object.Raw, mutatedData)
	if err != nil {
		review.Response.Warnings = append(review.Response.Warnings, err.Error())
		return
	}

	patchStrs := make([]string, 0, len(ops))
	for _, op := range ops {
		patchStrs = append(patchStrs, op.Json())
	}

	review.Response.PatchType = &m.patchType
	review.Response.Patch = []byte("[" + strings.Join(patchStrs, ",") + "]")
}
