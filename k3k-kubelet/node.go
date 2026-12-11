package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/virtual-kubelet/virtual-kubelet/node/nodeutil"
	"k8s.io/apiserver/pkg/server/dynamiccertificates"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"k8s.io/kubernetes/pkg/probe"
	"k8s.io/kubernetes/pkg/probe/tcp"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/rancher/k3k/pkg/controller"
	"github.com/rancher/k3k/pkg/controller/cluster/server"
	"github.com/rancher/k3k/pkg/k3s"
)

func (k *kubelet) registerNode(ctx context.Context, agentIP, podIP string, cfg config) error {
	tlsConfig, err := loadTLSConfig(cfg, k.token, agentIP, podIP)
	if err != nil {
		return fmt.Errorf("unable to get tls config: %w", err)
	}

	clientCA, err := loadClientCA(ctx, k.virtClient)
	if err != nil {
		return fmt.Errorf("unable to get client ca: %w", err)
	}

	auth, err := kubeletAuth(k.virtClient, k.name, clientCA)
	if err != nil {
		return fmt.Errorf("unable to setup kubelet auth: %w", err)
	}

	mux := http.NewServeMux()

	node, err := nodeutil.NewNode(
		k.name,
		k.newProviderFunc(cfg),
		nodeutil.WithClient(k.virtClient),
		nodeutil.AttachProviderRoutes(mux),
		nodeOpt(kubeletHandler(auth, mux, readyz(cfg.ServerIP)), tlsConfig, cfg.KubeletPort),
		func(c *nodeutil.NodeConfig) error {
			c.EventRecorder = k.virtEventRecorder
			return nil
		},
	)
	if err != nil {
		return fmt.Errorf("unable to start kubelet: %w", err)
	}

	k.node = node

	return nil
}

func nodeOpt(handler http.Handler, tlsConfig *tls.Config, port int) nodeutil.NodeOpt {
	return func(c *nodeutil.NodeConfig) error {
		c.Handler = handler
		c.TLSConfig = tlsConfig

		c.HTTPListenAddr = fmt.Sprintf(":%d", port)

		c.NodeSpec.Labels["kubernetes.io/role"] = "worker"
		c.NodeSpec.Labels["node-role.kubernetes.io/worker"] = "true"

		c.SkipDownwardAPIResolution = true

		return nil
	}
}

// kubeletHandler serves /readyz without authentication (used by the pod readiness probe)
// and authenticates and authorizes every other request
func kubeletHandler(auth nodeutil.Auth, routes, readyzHandler http.Handler) http.Handler {
	handler := http.NewServeMux()

	handler.Handle("/readyz", readyzHandler)
	handler.Handle("/", nodeutil.WithAuth(auth, routes))

	return handler
}

// kubeletAuth authenticates the kubelet API requests with client certificates signed by the
// virtual cluster client CA or with bearer tokens (TokenReview), and authorizes them against
// the virtual cluster API server (SubjectAccessReview), like a real kubelet in webhook mode.
func kubeletAuth(client kubernetes.Interface, nodeName string, clientCA dynamiccertificates.CAContentProvider) (nodeutil.Auth, error) {
	return nodeutil.WebhookAuth(client, nodeName, func(c *nodeutil.WebhookAuthConfig) error {
		c.AuthnConfig.ClientCertificateCAContentProvider = clientCA
		return nil
	})
}

// loadClientCA loads the client CA of the virtual cluster API server, used to verify the client
// certificates presented to the kubelet API (i.e. by the kube-apiserver), and reloads it when it changes
func loadClientCA(ctx context.Context, client kubernetes.Interface) (dynamiccertificates.CAContentProvider, error) {
	// the ConfigMap published by the kube-apiserver with its client CA
	const (
		purpose   = "client-ca"
		namespace = metav1.NamespaceSystem
		name      = "extension-apiserver-authentication"
		key       = "client-ca-file"
	)

	caProvider, err := dynamiccertificates.NewDynamicCAFromConfigMapController(purpose, namespace, name, key, client)
	if err != nil {
		return nil, err
	}

	// Run loads the CA in the background and keeps it updated. Startup doesn't wait for it, since
	// the virtual cluster API server can be unreachable (i.e. while restarting): until the CA is
	// loaded, client certificates are rejected
	go caProvider.Run(ctx, 1)

	return caProvider, nil
}

// loadTLSConfig function will request kubelet serving crt from k3s server and will use it to
// register a new node to the server, note that we use serving cert to allow adding IPSans to
// the certificate request
func loadTLSConfig(cfg config, token, agentIP, podIP string) (*tls.Config, error) {
	serviceName := fmt.Sprintf("%s.%s", server.ServiceName(cfg.ClusterName), cfg.ClusterNamespace)

	client := k3s.New(k3s.ClientConfig{
		ServerIP: serviceName,
		Token:    token,
		AgentIP:  agentIP,
		PodIP:    podIP,
		NodeName: controller.SafeConcatName(cfg.ClusterName, "server-0"),
	})

	var tlsCrt *tls.Certificate

	err := retry.OnError(controller.Backoff, func(err error) bool {
		return err == k3s.ErrServerNotReady
	}, func() error {
		var err error

		tlsCrt, err = client.GetServingKubeletCrt()

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("unable to request serving kubelet certificate: %w", err)
	}

	// client certificates are optional since callers like metrics-server authenticate with bearer tokens,
	// and they are verified against the client CA by the authenticator, like the kubelet does
	return &tls.Config{
		Certificates: []tls.Certificate{*tlsCrt},
		ClientAuth:   tls.RequestClientCert,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

func readyz(serverIP string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, errStr, _ := tcp.DoTCPProbe(net.JoinHostPort(serverIP, "443"), time.Second*5)
		if res != probe.Success {
			http.Error(w, errStr, http.StatusServiceUnavailable)
			return
		}

		_, _ = w.Write([]byte("ok"))
	})
}
