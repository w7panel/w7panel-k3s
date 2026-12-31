package main

import (
	"strings"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDomainBoundaryAndConflicts(t *testing.T) {
	suffixes := []string{"example.com"}
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"example.com", true}, {"panel.example.com", true}, {"*.app.example.com", true},
		{"badexample.com", false}, {"example.com.evil.test", false}, {"*", false},
	} {
		if got := allowedHost(tc.host, suffixes); got != tc.want {
			t.Errorf("allowedHost(%q)=%v, want %v", tc.host, got, tc.want)
		}
	}
	if !hostOverlap("*.example.com", "app.example.com") || !hostOverlap("*.example.com", "*.app.example.com") || hostOverlap("*.example.com", "other.test") {
		t.Fatal("Gateway route host conflict detection is incorrect")
	}
}

func TestEmptyHostSuffixesAllowValidHosts(t *testing.T) {
	for key, value := range map[string]string{
		"OUTER_NAMESPACE": "default", "OUTER_DEPLOYMENT": "test-k3s", "OUTER_SERVICE": "test-k3s",
		"ROUTE_PREFIX": "test", "GATEWAY_NAME": "gateway", "GATEWAY_NAMESPACE": "higress-system",
		"GATEWAY_HTTP_SECTION": "http", "GATEWAY_TLS_SECTION": "tls", "ALLOWED_HOST_SUFFIXES": "",
	} {
		t.Setenv(key, value)
	}
	if settings, err := loadSettings(); err != nil || len(settings.suffixes) != 0 {
		t.Fatalf("empty suffix list should be accepted: settings=%+v, err=%v", settings, err)
	}

	for _, tc := range []struct {
		host string
		want bool
	}{
		{"panel.example.com", true}, {"other.test", true},
		{"", false}, {"*", false}, {"bad..example.com", false},
	} {
		if got := allowedHost(tc.host, nil); got != tc.want {
			t.Errorf("allowedHost(%q, nil)=%v, want %v", tc.host, got, tc.want)
		}
	}

	s := settings{namespace: "default", deployment: "test-k3s", service: "test-k3s", prefix: "test", gatewayName: "gateway", gatewayNamespace: "higress-system", httpSection: "http", tlsSection: "tls"}
	ing := networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "panel", Namespace: "default"}}
	ing.Spec.Rules = []networkingv1.IngressRule{{Host: "panel.example.com"}}
	if routeObject(s, ing, "deployment-uid", false) == nil || routeObject(s, ing, "deployment-uid", true) != nil {
		t.Fatal("HTTP-only Ingress should produce only an HTTPRoute")
	}
}

func TestRouteNamesAndScopedHosts(t *testing.T) {
	s := settings{namespace: "default", deployment: "test-k3s", service: "test-k3s", prefix: strings.Repeat("a", 50), suffixes: []string{"example.com"}, gatewayName: "gateway", gatewayNamespace: "higress-system", httpSection: "http", tlsSection: "tls"}
	ing := networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "panel", Namespace: "default"}}
	ing.Spec.Rules = []networkingv1.IngressRule{{Host: "panel.example.com"}, {Host: "foreign.test"}}
	ing.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"panel.example.com"}, SecretName: "panel-tls"}}
	http := routeObject(s, ing, "deployment-uid", false)
	tls := routeObject(s, ing, "deployment-uid", true)
	if http == nil || tls == nil || len(http.GetName()) > 63 || http.GetName() == tls.GetName() {
		t.Fatal("invalid independent route identity")
	}
	if got := routeHosts(http); len(got) != 1 || got[0] != "panel.example.com" {
		t.Fatalf("unexpected HTTP hosts: %v", got)
	}
	if got := routeHosts(tls); len(got) != 1 || got[0] != "panel.example.com" {
		t.Fatalf("unexpected TLS hosts: %v", got)
	}
	if !owned(http, "deployment-uid") || owned(http, "foreign-uid") {
		t.Fatal("route ownership check failed")
	}
}
