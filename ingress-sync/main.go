package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const ownerLabel = "w7panel.io/ingress-sync"

var httpRoutes = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
var tlsRoutes = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "tlsroutes"}

type settings struct {
	namespace, deployment, service, prefix                 string
	suffixes                                               []string
	gatewayName, gatewayNamespace, httpSection, tlsSection string
}

func loadSettings() (settings, error) {
	s := settings{namespace: os.Getenv("OUTER_NAMESPACE"), deployment: os.Getenv("OUTER_DEPLOYMENT"), service: os.Getenv("OUTER_SERVICE"), prefix: os.Getenv("ROUTE_PREFIX"), gatewayName: os.Getenv("GATEWAY_NAME"), gatewayNamespace: os.Getenv("GATEWAY_NAMESPACE"), httpSection: os.Getenv("GATEWAY_HTTP_SECTION"), tlsSection: os.Getenv("GATEWAY_TLS_SECTION")}
	for _, raw := range strings.Split(os.Getenv("ALLOWED_HOST_SUFFIXES"), ",") {
		suffix := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), ".")
		if suffix == "" {
			continue
		}
		if !validDNS(suffix) {
			return s, fmt.Errorf("invalid allowedHostSuffixes entry %q", raw)
		}
		s.suffixes = append(s.suffixes, suffix)
	}
	if s.namespace == "" || s.deployment == "" || s.service == "" || s.prefix == "" || s.gatewayName == "" || s.gatewayNamespace == "" || s.httpSection == "" || s.tlsSection == "" {
		return s, fmt.Errorf("ingress sync configuration is incomplete")
	}
	return s, nil
}

func validDNS(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func allowedHost(raw string, suffixes []string) bool {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if strings.HasPrefix(host, "*.") {
		host = strings.TrimPrefix(host, "*.")
	}
	if !validDNS(host) {
		return false
	}
	if len(suffixes) == 0 {
		return true
	}
	for _, suffix := range suffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func routeName(prefix, namespace, name, kind string) string {
	digest := sha256.Sum256([]byte(namespace + "/" + name))
	if len(prefix) > 45 {
		prefix = strings.TrimSuffix(prefix[:45], "-")
	}
	suffix := "http"
	if kind == "TLSRoute" {
		suffix = "tls"
	}
	return fmt.Sprintf("%s-%x-%s", prefix, digest[:5], suffix)
}

func hostsFor(ing networkingv1.Ingress, tls bool, suffixes []string) []string {
	seen := map[string]bool{}
	add := func(host string) {
		host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
		if host == "" {
			return
		}
		if !allowedHost(host, suffixes) {
			log.Printf("跳过未授权域名 %s/%s: %s", ing.Namespace, ing.Name, host)
			return
		}
		seen[host] = true
	}
	if tls {
		for _, entry := range ing.Spec.TLS {
			for _, host := range entry.Hosts {
				add(host)
			}
		}
	} else {
		for _, rule := range ing.Spec.Rules {
			add(rule.Host)
		}
	}
	hosts := make([]string, 0, len(seen))
	for host := range seen {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}

func routeObject(s settings, ing networkingv1.Ingress, deploymentUID string, tls bool) *unstructured.Unstructured {
	kind, section, port := "HTTPRoute", s.httpSection, int64(80)
	if tls {
		kind, section, port = "TLSRoute", s.tlsSection, 443
	}
	hosts := hostsFor(ing, tls, s.suffixes)
	if len(hosts) == 0 {
		return nil
	}
	hostValues := make([]any, len(hosts))
	for i, host := range hosts {
		hostValues[i] = host
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1", "kind": kind,
		"metadata": map[string]any{
			"name": routeName(s.prefix, ing.Namespace, ing.Name, kind), "namespace": s.namespace,
			"labels":          map[string]any{ownerLabel: "true"},
			"ownerReferences": []any{map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "name": s.deployment, "uid": deploymentUID, "controller": true}},
		},
		"spec": map[string]any{
			"hostnames":  hostValues,
			"parentRefs": []any{map[string]any{"group": "gateway.networking.k8s.io", "kind": "Gateway", "name": s.gatewayName, "namespace": s.gatewayNamespace, "sectionName": section}},
			"rules":      routeRules(s.service, port, tls),
		},
	}}
}

func routeRules(service string, port int64, tls bool) []any {
	rule := map[string]any{"backendRefs": []any{map[string]any{"group": "", "kind": "Service", "name": service, "port": port, "weight": int64(1)}}}
	if !tls {
		rule["matches"] = []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/"}}}
	}
	return []any{rule}
}

func owned(route *unstructured.Unstructured, deploymentUID string) bool {
	if route.GetLabels()[ownerLabel] != "true" {
		return false
	}
	for _, ref := range route.GetOwnerReferences() {
		if ref.Kind == "Deployment" && string(ref.UID) == deploymentUID {
			return true
		}
	}
	return false
}

func hostOverlap(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return true
	}
	if strings.HasPrefix(a, "*.") && strings.HasPrefix(b, "*.") {
		a, b = strings.TrimPrefix(a, "*."), strings.TrimPrefix(b, "*.")
		return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
	}
	if strings.HasPrefix(a, "*.") {
		return strings.HasSuffix(b, strings.TrimPrefix(a, "*"))
	}
	if strings.HasPrefix(b, "*.") {
		return strings.HasSuffix(a, strings.TrimPrefix(b, "*"))
	}
	return false
}

func routeHosts(route *unstructured.Unstructured) []string {
	values, _, _ := unstructured.NestedStringSlice(route.Object, "spec", "hostnames")
	return values
}

func conflicts(want *unstructured.Unstructured, existing []*unstructured.Unstructured, deploymentUID string) bool {
	for _, other := range existing {
		if owned(other, deploymentUID) {
			continue
		}
		otherHosts := routeHosts(other)
		if len(otherHosts) == 0 {
			otherHosts = []string{""}
		}
		for _, a := range routeHosts(want) {
			for _, b := range otherHosts {
				if hostOverlap(a, b) {
					log.Printf("路由 %s 与 %s/%s 的域名 %s 冲突", want.GetName(), other.GetKind(), other.GetName(), a)
					return true
				}
			}
		}
	}
	return false
}

func sameSpec(a, b *unstructured.Unstructured) bool {
	return reflect.DeepEqual(a.Object["spec"], b.Object["spec"])
}

func syncOnce(ctx context.Context, child kubernetes.Interface, outer kubernetes.Interface, routes dynamic.Interface, s settings) (string, error) {
	list, err := child.NetworkingV1().Ingresses("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	owner, err := outer.AppsV1().Deployments(s.namespace).Get(ctx, s.deployment, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	uid := string(owner.UID)
	existing := map[string]*unstructured.Unstructured{}
	var all []*unstructured.Unstructured
	for _, gvr := range []schema.GroupVersionResource{httpRoutes, tlsRoutes} {
		items, err := routes.Resource(gvr).Namespace(s.namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return "", err
		}
		for i := range items.Items {
			item := items.Items[i].DeepCopy()
			key := gvr.Resource + "/" + item.GetName()
			existing[key] = item
			all = append(all, item)
		}
	}
	desired := map[string]*unstructured.Unstructured{}
	for _, ing := range list.Items {
		for _, tls := range []bool{false, true} {
			want := routeObject(s, ing, uid, tls)
			if want == nil {
				continue
			}
			gvr := httpRoutes
			if tls {
				gvr = tlsRoutes
			}
			key := gvr.Resource + "/" + want.GetName()
			current := existing[key]
			if current != nil && !owned(current, uid) {
				log.Printf("跳过归属不符的外层路由 %s", key)
				continue
			}
			if conflicts(want, all, uid) {
				continue
			}
			desired[key] = want
			client := routes.Resource(gvr).Namespace(s.namespace)
			if current == nil {
				if _, err := client.Create(ctx, want, metav1.CreateOptions{}); err != nil {
					return "", err
				}
			} else if !sameSpec(current, want) {
				want.SetResourceVersion(current.GetResourceVersion())
				if _, err := client.Update(ctx, want, metav1.UpdateOptions{}); err != nil {
					return "", err
				}
			}
		}
	}
	for key, old := range existing {
		if !owned(old, uid) || desired[key] != nil {
			continue
		}
		gvr := httpRoutes
		if old.GetKind() == "TLSRoute" {
			gvr = tlsRoutes
		}
		resourceVersion, oldUID := old.GetResourceVersion(), old.GetUID()
		err := routes.Resource(gvr).Namespace(s.namespace).Delete(ctx, old.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &oldUID, ResourceVersion: &resourceVersion}})
		if err != nil && !apierrors.IsNotFound(err) {
			return "", err
		}
	}
	return list.ResourceVersion, nil
}

func main() {
	kubeconfig := flag.String("inner-kubeconfig", "/run/inner-kubeconfig/config", "内层 K3s kubeconfig")
	flag.Parse()
	s, err := loadSettings()
	if err != nil {
		log.Fatal(err)
	}
	parentConfig, err := rest.InClusterConfig()
	if err != nil {
		log.Fatal(err)
	}
	parentConfig.QPS, parentConfig.Burst = 5, 10
	outer, err := kubernetes.NewForConfig(parentConfig)
	if err != nil {
		log.Fatal(err)
	}
	routes, err := dynamic.NewForConfig(parentConfig)
	if err != nil {
		log.Fatal(err)
	}
	for {
		innerConfig, err := clientcmd.BuildConfigFromFlags("", *kubeconfig)
		if err != nil {
			log.Printf("等待内层 kubeconfig: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		innerConfig.QPS, innerConfig.Burst = 5, 10
		child, err := kubernetes.NewForConfig(innerConfig)
		if err != nil {
			log.Printf("连接内层 API: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		resourceVersion, err := syncOnce(ctx, child, outer, routes, s)
		cancel()
		if err != nil {
			log.Printf("同步 Ingress 失败: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		seconds := int64(30)
		ctx, cancel = context.WithTimeout(context.Background(), 35*time.Second)
		watcher, err := child.NetworkingV1().Ingresses("").Watch(ctx, metav1.ListOptions{ResourceVersion: resourceVersion, TimeoutSeconds: &seconds})
		if err != nil {
			cancel()
			log.Printf("监听内层 Ingress 失败: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		select {
		case <-watcher.ResultChan():
		case <-ctx.Done():
		}
		watcher.Stop()
		cancel()
		time.Sleep(300 * time.Millisecond)
	}
}
