package server

import (
	"bytes"
	"embed"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v4"
	"k8s.io/apimachinery/pkg/util/sets"

	corev1 "k8s.io/api/core/v1"

	"github.com/rancher/k3k/pkg/apis/k3k.io/v1beta1"
	"github.com/rancher/k3k/pkg/controller"
)

//go:embed templates/*
var templates embed.FS

// serverConfig are few options from k3s server options that will
// construct the yaml config file for k3s server
type serverConfig struct {
	ClusterCIDR        string   `yaml:"cluster-cidr,omitempty"`
	ClusterDNS         string   `yaml:"cluster-dns,omitempty"`
	ClusterInit        bool     `yaml:"cluster-init,omitempty"`
	DisableAgent       bool     `yaml:"disable-agent,omitempty"`
	Disable            []string `yaml:"disable,omitempty"`
	EgressSelectorMode string   `yaml:"egress-selector-mode,omitempty"`
	KubeAPIServerArg   []string `yaml:"kube-apiserver-arg,omitempty"`
	Server             string   `yaml:"server,omitempty"`
	ServiceCIDR        string   `yaml:"service-cidr,omitempty"`
	TLSSAN             []string `yaml:"tls-san,omitempty"`
	Token              string   `yaml:"token,omitempty"`
}

// Config returns the Secret holding the k3s configuration file for a server, built for
// either the init server or a joining one. The extraSANs are added to the TLS SANs of the
// server certificate.
func (s *Server) Config(init bool, service *corev1.Service, extraSANs ...string) (*corev1.Secret, error) {
	name := configSecretName(s.cluster.Name, init)

	serverConfig := buildServerConfig(s.cluster, init, service, s.token, extraSANs...)

	config, err := yaml.Marshal(serverConfig)
	if err != nil {
		return nil, err
	}

	return &corev1.Secret{
		Kind:       "Secret",
		APIVersion: "v1",
		Name:       name,
		Namespace:  s.cluster.Namespace,
		Data: map[string][]byte{
			"config.yaml": config,
		},
	}, nil
}

func buildServerConfig(cluster *v1beta1.Cluster, initServer bool, service *corev1.Service, token string, extraSANs ...string) serverConfig {
	serviceIP := service.Spec.ClusterIP

	sans := sets.NewString(cluster.Spec.TLSSANs...)
	sans.Insert(extraSANs...)
	sans.Insert(
		serviceIP,
		ServiceName(cluster.Name),
		fmt.Sprintf("%s.%s", ServiceName(cluster.Name), cluster.Namespace),
	)
	// addresses assigned by the expose configuration (i.e. the LoadBalancer ingress)
	sans.Insert(LoadBalancerSANs(service)...)

	cluster.Status.TLSSANs = sans.List()

	serverConfig := serverConfig{
		ClusterInit: true,
		Token:       token,
		TLSSAN:      cluster.Status.TLSSANs,
		ServiceCIDR: cluster.Status.ServiceCIDR,
		ClusterCIDR: cluster.Status.ClusterCIDR,
		ClusterDNS:  cluster.Spec.ClusterDNS,
	}

	if !initServer {
		serverConfig.Server = "https://" + serviceIP
	}

	// shared and hcp modes both run K3s with --disable-agent (agentless server).
	switch cluster.Spec.Mode {
	case "", v1beta1.SharedClusterMode:
		serverConfig.DisableAgent = true
		serverConfig.EgressSelectorMode = "disabled"
		serverConfig.Disable = []string{"servicelb", "traefik", "metrics-server", "local-storage"}
	case v1beta1.HCPClusterMode:
		serverConfig.DisableAgent = true
		// Tunnel apiserver egress through the k3s-agent WebSocket: the
		// apiserver has no route to the virtual cluster's pod CIDR and
		// bypasses kube-proxy when dialing pod IPs (webhooks, log/exec).
		// "cluster" is the only safe mode — "agent" lets pod dials go
		// direct (no route, fails); "pod" only permits pod IPs the agent
		// has already watched, so a newly-created pod's IP is rejected
		// and tears down the remotedialer session, making kubelet streams
		// flaky. See k3s pkg/agent/tunnel/tunnel.go.
		serverConfig.EgressSelectorMode = "cluster"
		// Disable the apiserver's built-in endpoint reconciler so K3k can
		// own default/kubernetes Endpoints and point it at the externally
		// reachable host:port (NodePort / LB / Ingress).
		serverConfig.KubeAPIServerArg = append(serverConfig.KubeAPIServerArg, "endpoint-reconciler-type=none")
	default:
		// virtual mode needs no extra config, and any other mode is rejected by the CRD validation
	}

	return serverConfig
}

func configSecretName(clusterName string, init bool) string {
	if !init {
		return controller.SafeConcatNameWithPrefix(clusterName, configName)
	}

	return controller.SafeConcatNameWithPrefix(clusterName, initConfigName)
}

// Entrypoint returns the Secret holding the entrypoint script of the server pods.
func (s *Server) Entrypoint() (*corev1.Secret, error) {
	name := entrypointSecretName(s.cluster.Name)

	serverEntrypoint, err := s.parseEntrypointTemplate()
	if err != nil {
		return nil, err
	}

	return &corev1.Secret{
		Kind:       "Secret",
		APIVersion: "v1",
		Name:       name,
		Namespace:  s.cluster.Namespace,
		Data: map[string][]byte{
			"entrypoint.sh": serverEntrypoint,
		},
	}, nil
}

func entrypointSecretName(clusterName string) string {
	return controller.SafeConcatNameWithPrefix(clusterName, entrypointName)
}

func (s *Server) parseEntrypointTemplate() ([]byte, error) {
	tmpl, err := templates.ReadFile(filepath.Join(templatesDir, entrypointTemplateName))
	if err != nil {
		return nil, err
	}

	tmplCmd, err := template.New("").Option("missingkey=error").Parse(string(tmpl))
	if err != nil {
		return nil, err
	}

	var output bytes.Buffer

	mode := "single"
	if *s.cluster.Spec.Servers > 1 {
		mode = "ha"
	}

	var runtimeClass string
	if s.cluster.Spec.RuntimeClassName != nil {
		runtimeClass = *s.cluster.Spec.RuntimeClassName
	}

	err = tmplCmd.Execute(&output, map[string]string{
		"ETCD_DIR":      k3sEtcdDataDir,
		"INIT_CONFIG":   filepath.Join(k3sInitConfigDir, "config.yaml"),
		"SERVER_CONFIG": filepath.Join(k3sConfigDir, "config.yaml"),
		"CLUSTER_MODE":  mode,
		"K3K_MODE":      string(s.cluster.Spec.Mode),
		"EXTRA_ARGS":    strings.Join(s.cluster.Spec.ServerArgs, " "),
		"RUNTIME_CLASS": runtimeClass,
		"LOG_FILE":      k3sLogFile,
	})
	if err != nil {
		return nil, err
	}

	return output.Bytes(), nil
}
