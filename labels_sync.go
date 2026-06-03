package main

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/sower-proxy/deferlog/log"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3"
	"gitlab.yellow.virtaitech.com/orion-k8s-integration/orionctl/v3/api"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type NodeInfo struct {
	Name   string
	IP     string
	Labels map[string]string
	Role   string
}

var lastNodeLabels map[string]map[string]string         // 保存上次的节点状态
var lastSyncedNodeLabels map[string]map[string][]string // 保存上次同步到controller侧的节点标签

func DoLabelsSync() error {
	clientset, err := getK8sClient()
	if err != nil {
		return err
	}

	lastNodeLabels = make(map[string]map[string]string)
	lastSyncedNodeLabels = make(map[string]map[string][]string)

	// 获取节点列表
	nodeList, err := clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return err
	}

	//首次获取集群内所有节点的标签
	var initLastNodeLabels = make(map[string]map[string]string)
	var initLastSyncedNodeLabels = make(map[string]map[string][]string)

	var nodes []NodeInfo
	var nodeLabels []api.NodeLabelInfo
	for _, node := range nodeList.Items {
		nodeInfo := NodeInfo{
			Name:   node.Name,
			Labels: node.Labels,
			IP:     getNodeIP(&node),
			Role:   getNodeRole(&node),
		}
		nodes = append(nodes, nodeInfo)
		initLastNodeLabels[node.Name] = node.Labels

		nodeIp := getNodeIP(&node)
		if nodeIp == "" {
			log.Warn().Msgf("get ip failed for node:%s", node.Name)
			continue
		}

		filteredLabels := convertLables(node.Labels)
		nodeLableInfo := api.NodeLabelInfo{
			IP:     nodeIp,
			Labels: filteredLabels,
		}
		initLastSyncedNodeLabels[node.Name] = filteredLabels

		nodeLabels = append(nodeLabels, nodeLableInfo)
	}

	//wait controller initialed
	time.Sleep(3 * time.Second)
	err = orionctl.SyncLabels(nodeLabels)
	if err != nil {
		log.Error().Msgf("sync cluster labels info to controller failed with error:%v", err)
		// return err
	} else {
		lastNodeLabels = initLastNodeLabels
		lastSyncedNodeLabels = initLastSyncedNodeLabels
	}

	go func() {
		watcher := NewNodeLabelWatcher(clientset)
		watcher.WatchNodeLabels()
	}()

	printNodeLabels(nodes)

	return nil
}

func convertLables(lables map[string]string) map[string][]string {
	ret := map[string][]string{}
	for k, v := range lables {
		if _, ok := LableFilterMap[k]; !ok && len(LableFilterMap) != 0 {
			continue
		}

		ret[k] = []string{v}
	}
	return ret
}

func getNodeIP(node *v1.Node) string {
	for _, address := range node.Status.Addresses {
		if address.Type == v1.NodeInternalIP {
			return address.Address
		}
	}
	return ""
}

func getNodeRole(node *v1.Node) string {
	// 通常节点角色存储在 node-role.kubernetes.io/<role> 标签中
	for labelKey, labelValue := range node.Labels {
		if labelKey == "node-role.kubernetes.io/control-plane" ||
			labelKey == "node-role.kubernetes.io/master" {
			return "control-plane"
		}
		if labelKey == "kubernetes.io/role" {
			return labelValue
		}
	}
	return "worker"
}

func printNodeLabels(nodes []NodeInfo) {
	fmt.Println("=== Kubernetes 集群节点标签 ===")
	fmt.Printf("总节点数: %d\n\n", len(nodes))

	for i, node := range nodes {
		fmt.Printf("%d. 节点名称: %s\n", i+1, node.Name)
		fmt.Printf("   IP地址: %s\n", node.IP)
		fmt.Printf("   节点角色: %s\n", node.Role)

		if len(node.Labels) == 0 {
			fmt.Printf("   标签: 无\n")
		} else {
			fmt.Printf("   标签 (%d个):\n", len(node.Labels))
			for key, value := range node.Labels {
				fmt.Printf("     - %s: %s\n", key, value)
			}
		}
		fmt.Println()
	}
}

func getK8sClient() (*kubernetes.Clientset, error) {
	// 多种方式获取 kubeconfig
	kubeconfig := getKubeconfigPath()

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		// 尝试使用 InCluster 配置（在集群内运行）
		config, err = clientcmd.DefaultClientConfig.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("无法创建 Kubernetes 配置: %v", err)
		}
	}

	return kubernetes.NewForConfig(config)
}

func getKubeconfigPath() string {
	// 1. 环境变量
	// if kubeconfig := os.Getenv("KUBECONFIG"); kubeconfig != "" {
	// 	return kubeconfig
	// }

	// // 2. 用户主目录
	// if home := homedir.HomeDir(); home != "" {
	// 	return filepath.Join(home, ".kube", "config")
	// }

	return "" // 使用默认配置
}

type NodeLabelWatcher struct {
	clientset *kubernetes.Clientset
}

func NewNodeLabelWatcher(clientset *kubernetes.Clientset) *NodeLabelWatcher {
	return &NodeLabelWatcher{
		clientset: clientset,
	}
}

func (w *NodeLabelWatcher) WatchNodeLabels() {
	for {
		// 先获取当前所有节点的状态
		list, err := w.clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
		if err != nil {
			log.Error().Msgf("nodes list failed with error:%v", err)
			time.Sleep(3 * time.Second)
			continue
		}

		rv := list.ResourceVersion

		// fmt.Println("开始监控节点标签变化...")
		log.Info().Msg("start listening node's lables changes")

		// 创建 watcher
		watcher, err := w.clientset.CoreV1().Nodes().Watch(context.TODO(), metav1.ListOptions{
			ResourceVersion: rv,
		})
		if err != nil {
			log.Error().Msgf("start watch failed with error:%v", err)
			time.Sleep(3 * time.Second)
			continue
		}

	watchLoop:
		for event := range watcher.ResultChan() {
			node, ok := event.Object.(*v1.Node)
			if !ok {
				continue
			}

			switch event.Type {
			case watch.Added:
				w.handleNodeAdded(node)
			case watch.Modified:
				w.handleNodeModified(node)
			case watch.Deleted:
				w.handleNodeDeleted(node)
			case watch.Error:
				log.Error().Msgf("watch get error: %v", event.DeepCopy().Object)
				break watchLoop
			}
		}

		time.Sleep(3 * time.Second)
		log.Info().Msg("node label watch restarting")
	}

}

func (w *NodeLabelWatcher) handleNodeAdded(node *v1.Node) {
	log.Info().Msgf("[Add] node:%s", node.Name)
	err := w.handleNodeLabelsSync(node)
	if err != nil {
		// log.Err().Msgf("")
		log.Error().Msgf("sync node:%s labels failed with error:%v", node.Name, err)
	}
}

func (w *NodeLabelWatcher) handleNodeModified(node *v1.Node) {
	oldLabels, exists := lastNodeLabels[node.Name]
	if !exists {
		// 如果没有旧状态，当作新增处理
		w.handleNodeAdded(node)
		return
	}

	// 检查标签是否真的发生了变化
	if reflect.DeepEqual(oldLabels, node.Labels) {
		// 标签没有变化，忽略这个 Modified 事件
		return
	}

	log.Debug().Msgf("[Modified] node:%s", node.Name)
	// 打印变化的标签
	changedLabels := w.getChangedLabels(oldLabels, node.Labels)
	for _, change := range changedLabels {
		log.Debug().Msgf("node:%s  - %s\n", node.Name, change)
	}

	w.handleNodeLabelsSync(node)
}

func (w *NodeLabelWatcher) handleNodeDeleted(node *v1.Node) {
	log.Info().Msgf("[Delete] node:%s", node.Name)
	nodeIp := getNodeIP(node)
	if nodeIp == "" {
		log.Warn().Msgf("get ip failed for node:%s", node.Name)
		return
	}
	var nodeLabels []api.NodeLabelInfo
	nodeLableInfo := api.NodeLabelInfo{
		IP: nodeIp,
	}
	nodeLabels = append(nodeLabels, nodeLableInfo)

	err := orionctl.SyncLabels(nodeLabels)
	if err != nil {
		log.Warn().Msgf("sync node:%s lables failed with error:%v", node.Name, err)
	}
	delete(lastNodeLabels, node.Name)
	delete(lastSyncedNodeLabels, node.Name)
}

func (w *NodeLabelWatcher) getChangedLabels(oldLabels, newLabels map[string]string) []string {
	var changes []string

	// 检查新增或修改的标签
	for key, newValue := range newLabels {
		oldValue, exists := oldLabels[key]
		if !exists {
			changes = append(changes, fmt.Sprintf("新增: %s=%s", key, newValue))
		} else if oldValue != newValue {
			changes = append(changes, fmt.Sprintf("修改: %s: %s -> %s", key, oldValue, newValue))
		}
	}

	// 检查删除的标签
	for key := range oldLabels {
		if _, exists := newLabels[key]; !exists {
			changes = append(changes, fmt.Sprintf("删除: %s", key))
		}
	}

	return changes
}

func (w *NodeLabelWatcher) handleNodeLabelsSync(node *v1.Node) error {
	if len(node.Labels) == 0 {
		log.Debug().Msgf("node:%s has no lables", node.Name)
	}

	nodeIp := getNodeIP(node)
	if nodeIp == "" {
		log.Warn().Msgf("get ip failed for node:%s", node.Name)
		return fmt.Errorf("get ip failed for node:%s", node.Name)
	}
	var nodeLabels []api.NodeLabelInfo
	filteredLabels := convertLables(node.Labels)
	nodeLableInfo := api.NodeLabelInfo{
		IP:     nodeIp,
		Labels: filteredLabels,
	}

	oldSyncedLabels, exist := lastSyncedNodeLabels[node.Name]
	if exist {
		// 检查标签是否真的发生了变化
		if reflect.DeepEqual(oldSyncedLabels, filteredLabels) {
			// 同步的标签没有变化，忽略这个 Modified 事件
			log.Debug().Msgf("node:%s don't need do label sync", node.Name)
			return nil
		}
	}

	nodeLabels = append(nodeLabels, nodeLableInfo)

	log.Debug().Msgf("node:%s has lables num:%d", node.Name, len(node.Labels))
	log.Debug().Msgf("node:%s has lables:%v", node.Name, node.Labels)

	err := orionctl.SyncLabels(nodeLabels)
	if err != nil {
		log.Warn().Msgf("sync node:%s lables failed with error:%v", node.Name, err)
		return err
	}

	lastNodeLabels[node.Name] = node.Labels
	lastSyncedNodeLabels[node.Name] = filteredLabels

	return nil
}
