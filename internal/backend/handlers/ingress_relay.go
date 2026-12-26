package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
	"golang.org/x/sync/singleflight"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// App ingress relay: an optional HTTP listener that accepts requests for
// hostnames in the managed DNS zones and forwards them to the owning
// cluster's ingress controller - through a Kubernetes API port-forward,
// so it works even when node IPs are unreachable (kind, NAT, home labs).

// ingressForward is one cached port-forward to a cluster's ingress pod.
type ingressForward struct {
	local  string
	scheme string // http | https (upstream)
	stop   chan struct{}
	done   chan struct{} // closed when the tunnel ends
}

// ingressListener is one bound relay listener (HTTP or HTTPS).
type ingressListener struct {
	srv  *http.Server
	ln   net.Listener
	addr string
	tls  bool
}

type ingressRuntime struct {
	mu        sync.Mutex
	listeners []ingressListener
	forwards  map[string]*ingressForward // cluster ID -> forward
	sf        singleflight.Group
}

// splitAddrList splits a comma-separated listen-address list.
func splitAddrList(addr string) []string {
	var out []string
	for _, part := range strings.Split(addr, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// StartIngressRelay starts the relay on one or more comma-separated
// addresses ("" = off, already running = no-op), e.g. ":80,:443". TLS is
// used on port 443 (or when a certificate pair is configured) - without a
// pair a self-signed certificate is generated. Plain listeners redirect to
// HTTPS when a TLS listener runs alongside them.
func (s *Server) StartIngressRelay(addr, certFile, keyFile string) error {
	addrs := splitAddrList(addr)
	certFile, keyFile = strings.TrimSpace(certFile), strings.TrimSpace(keyFile)
	rt := &s.ingressRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(addrs) == 0 || len(rt.listeners) > 0 {
		return nil
	}
	// TLS is per listener: an explicitly configured pair turns it on for
	// all, otherwise only the 443 listener speaks TLS (80 stays plain and
	// redirects).
	explicitTLS := certFile != "" || keyFile != ""
	useTLS := func(a string) bool {
		return explicitTLS || portOf(a) == "443"
	}
	anyTLS := false
	for _, a := range addrs {
		if useTLS(a) {
			anyTLS = true
		}
	}
	if anyTLS && (certFile == "" || keyFile == "") {
		var err error
		certFile, keyFile, err = s.ingressSelfSignedCert()
		if err != nil {
			return err
		}
	}

	// Bind everything first: a failed bind leaves the running relay alone.
	var opened []ingressListener
	fail := func(err error) error {
		for _, l := range opened {
			_ = l.srv.Close()
		}
		return err
	}
	for _, a := range addrs {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			return fail(fmt.Errorf("ingress relay listen on %s: %w", a, err))
		}
		withTLS := useTLS(a)
		var handler http.Handler = http.HandlerFunc(s.serveIngress)
		if !withTLS && anyTLS {
			handler = http.HandlerFunc(redirectToHTTPS)
		}
		srv := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			// No ReadTimeout/WriteTimeout: the relay proxies arbitrary app
			// traffic, including streaming and long-lived (websocket)
			// connections, which a write deadline would cut. Header and
			// idle deadlines cover the slowloris case.
		}
		opened = append(opened, ingressListener{srv: srv, ln: ln, addr: ln.Addr().String(), tls: withTLS})
	}
	s.stopIngressLocked()
	rt.listeners = opened
	for _, l := range opened {
		l := l
		go func() {
			if l.tls {
				_ = l.srv.ServeTLS(l.ln, certFile, keyFile)
			} else {
				_ = l.srv.Serve(l.ln)
			}
		}()
	}
	return nil
}

// redirectToHTTPS sends a plain-HTTP request to the HTTPS listener.
func redirectToHTTPS(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if !validRelayHost(host) {
		http.Error(w, "bad host", http.StatusBadRequest)
		return
	}
	if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
		host = "[" + host + "]" // re-bracket an IPv6 literal for the URL
	}
	http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
}

// validRelayHost accepts only a bare hostname or IP literal: no scheme, path,
// userinfo or control characters, so the raw Host header cannot inject into
// the redirect Location.
func validRelayHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, c := range host {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// portOf returns the port of a listen address ("" when it has none).
func portOf(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil {
		return port
	}
	return ""
}

// ingressSelfSignedCert returns the relay's self-signed certificate,
// generating and persisting it (data-dir/ingress) on first use. SANs cover
// the current zones and their wildcards; the pair is regenerated when the
// zones no longer all fit the stored certificate.
func (s *Server) ingressSelfSignedCert() (string, string, error) {
	dir := filepath.Join(s.cfg.DataDir, "ingress")
	certFile := filepath.Join(dir, "tls.crt")
	keyFile := filepath.Join(dir, "tls.key")
	desired := s.relaySANs()
	if pair, err := tls.LoadX509KeyPair(certFile, keyFile); err == nil {
		if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && dnsNamesCover(leaf.DNSNames, desired) {
			return certFile, keyFile, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate relay key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return "", "", fmt.Errorf("generate relay serial: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "HarborMaster ingress relay"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	tmpl.DNSNames = desired
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", fmt.Errorf("generate relay certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", fmt.Errorf("encode relay key: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("create relay cert dir: %w", err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	return certFile, keyFile, nil
}

// relaySANs returns the certificate names the relay should cover: every zone
// apex and its wildcard.
func (s *Server) relaySANs() []string {
	var sans []string
	if s.dnsZones != nil {
		if zones, err := s.dnsZones.List(context.Background()); err == nil {
			for _, z := range zones {
				d := model.NormalizeDNSDomain(z.Domain)
				if d != "" {
					sans = append(sans, d, "*."+d)
				}
			}
		}
	}
	return sans
}

// dnsNamesCover reports whether existing already includes every desired name
// (case-insensitive).
func dnsNamesCover(existing, desired []string) bool {
	set := make(map[string]bool, len(existing))
	for _, n := range existing {
		set[strings.ToLower(n)] = true
	}
	for _, n := range desired {
		if !set[strings.ToLower(n)] {
			return false
		}
	}
	return true
}

// StopIngressRelay stops the relay and every cached port-forward.
func (s *Server) StopIngressRelay() {
	rt := &s.ingressRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	s.stopIngressLocked()
}

func (s *Server) stopIngressLocked() {
	rt := &s.ingressRuntime
	for _, l := range rt.listeners {
		_ = l.srv.Close()
	}
	for _, fw := range rt.forwards {
		close(fw.stop)
	}
	rt.listeners, rt.forwards = nil, nil
}

// IngressStatus reports the relay's bound addresses and whether it runs.
func (s *Server) IngressStatus() (string, bool) {
	rt := &s.ingressRuntime
	rt.mu.Lock()
	defer rt.mu.Unlock()
	addrs := make([]string, 0, len(rt.listeners))
	for _, l := range rt.listeners {
		addrs = append(addrs, l.addr)
	}
	return strings.Join(addrs, ", "), len(rt.listeners) > 0
}

// serveIngress is the relay's HTTP handler.
func (s *Server) serveIngress(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSuffix(r.Host, "."))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	local, scheme, err := s.ingressBackend(r.Context(), host)
	if err != nil {
		http.Error(w, "no ingress route for "+host+": "+err.Error(), http.StatusBadGateway)
		return
	}
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: scheme, Host: local})
	if scheme == "https" {
		// The ingress serves a self-signed cert on its internal port.
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		proxy.Transport = transport
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		http.Error(w, "ingress upstream error: "+err.Error(), http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}

// ingressBackend resolves a request host to a local port-forward address:
// the owning zone, then the cluster (record attribution, else the single
// cluster of the zone), then a cached port-forward to its ingress pod.
func (s *Server) ingressBackend(ctx context.Context, host string) (string, string, error) {
	if s.dnsZones == nil {
		return "", "", fmt.Errorf("DNS zones unavailable")
	}
	zones, err := s.dnsZones.List(ctx)
	if err != nil {
		return "", "", fmt.Errorf("list DNS zones: %w", err)
	}
	zone := ""
	for _, z := range zones {
		d := model.NormalizeDNSDomain(z.Domain)
		if d == "" {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			if len(d) > len(zone) {
				zone = d
			}
		}
	}
	if zone == "" {
		return "", "", fmt.Errorf("host is not in a managed DNS zone")
	}
	clusters, err := s.store.List(ctx)
	if err != nil {
		return "", "", fmt.Errorf("list clusters: %w", err)
	}
	rel := "@"
	if host != zone {
		rel = strings.TrimSuffix(host, "."+zone)
	}
	owner := ""
	if s.dnsRecords != nil {
		if records, err := s.dnsRecords.List(ctx); err == nil {
			for _, rec := range records {
				if model.NormalizeDNSDomain(rec.Domain) != zone || !strings.EqualFold(rec.Name, rel) {
					continue
				}
				if name, ok := strings.CutPrefix(rec.ClusterID, "app:"); ok {
					owner = name
					break
				}
			}
		}
	}
	var candidates []model.ClusterRecord
	for _, rec := range clusters {
		if strings.TrimSpace(rec.Kubeconfig) == "" {
			continue
		}
		if owner != "" {
			if rec.Name == owner {
				candidates = []model.ClusterRecord{rec}
				break
			}
			continue
		}
		if model.NormalizeDNSDomain(rec.Config.ClusterDomain) == zone {
			candidates = append(candidates, rec)
		}
	}
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("no reachable cluster owns zone %s", zone)
	}
	if len(candidates) > 1 {
		return "", "", fmt.Errorf("%d clusters own zone %s; sync the app host to attribute it", len(candidates), zone)
	}
	return s.ingressForwardFor(ctx, candidates[0])
}

// ingressForwardFor returns (starting when needed) the cached port-forward
// for a cluster's ingress controller.
func (s *Server) ingressForwardFor(ctx context.Context, rec model.ClusterRecord) (string, string, error) {
	rt := &s.ingressRuntime
	rt.mu.Lock()
	if fw := rt.forwards[rec.ID]; fw != nil {
		local, scheme := fw.local, fw.scheme
		rt.mu.Unlock()
		return local, scheme, nil
	}
	rt.mu.Unlock()

	v, err, _ := rt.sf.Do(rec.ID, func() (any, error) {
		local, scheme, stop, done, err := startIngressForward(ctx, rec)
		if err != nil {
			return nil, err
		}
		rt.mu.Lock()
		if rt.forwards == nil {
			rt.forwards = map[string]*ingressForward{}
		}
		if old := rt.forwards[rec.ID]; old != nil {
			close(old.stop)
		}
		rt.forwards[rec.ID] = &ingressForward{local: local, scheme: scheme, stop: stop, done: done}
		rt.mu.Unlock()
		// Self-heal: a tunnel that ends on its own (cluster restart,
		// network drop) is evicted so the next request re-establishes it.
		go func() {
			<-done
			rt.mu.Lock()
			if cur := rt.forwards[rec.ID]; cur != nil && cur.done == done {
				delete(rt.forwards, rec.ID)
			}
			rt.mu.Unlock()
		}()
		return [2]string{local, scheme}, nil
	})
	if err != nil {
		return "", "", err
	}
	both := v.([2]string)
	return both[0], both[1], nil
}

// startIngressForward opens a Kubernetes API port-forward to the ingress
// controller pod and returns the local address, upstream scheme, stop
// channel and a channel closed when the tunnel ends.
func startIngressForward(ctx context.Context, rec model.ClusterRecord) (string, string, chan struct{}, chan struct{}, error) {
	client, err := k8s.ConnectFromKubeconfig(rec.Kubeconfig, rec, 30*time.Second)
	if err != nil {
		return "", "", nil, nil, err
	}
	if client.RestConfig == nil {
		return "", "", nil, nil, fmt.Errorf("cluster %s has no REST config", rec.Name)
	}
	svc, err := ingressControllerService(ctx, client)
	if err != nil {
		return "", "", nil, nil, err
	}
	pod, remotePort, scheme, err := ingressControllerPod(ctx, client, svc)
	if err != nil {
		return "", "", nil, nil, err
	}

	path := fmt.Sprintf("%s/api/v1/namespaces/%s/pods/%s/portforward",
		strings.TrimRight(client.RestConfig.Host, "/"), pod.Namespace, pod.Name)
	reqURL, err := url.Parse(path)
	if err != nil {
		return "", "", nil, nil, err
	}
	transport, upgrader, err := spdy.RoundTripperFor(client.RestConfig)
	if err != nil {
		return "", "", nil, nil, err
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, reqURL)
	stop := make(chan struct{})
	ready := make(chan struct{})
	done := make(chan struct{})
	fw, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"},
		[]string{fmt.Sprintf("0:%d", remotePort)}, stop, ready, io.Discard, io.Discard)
	if err != nil {
		return "", "", nil, nil, err
	}
	go func() {
		defer close(done)
		_ = fw.ForwardPorts()
	}()
	select {
	case <-ready:
	case <-time.After(15 * time.Second):
		close(stop)
		return "", "", nil, nil, fmt.Errorf("port-forward to %s/%s timed out", pod.Namespace, pod.Name)
	case <-ctx.Done():
		close(stop)
		return "", "", nil, nil, ctx.Err()
	}
	ports, err := fw.GetPorts()
	if err != nil || len(ports) == 0 {
		close(stop)
		return "", "", nil, nil, fmt.Errorf("port-forward reported no local port")
	}
	return fmt.Sprintf("127.0.0.1:%d", ports[0].Local), scheme, stop, done, nil
}

// ingressControllerService finds the ingress controller's Service
// (ingress/nginx/traefik-named services win, then kube-system ones).
func ingressControllerService(ctx context.Context, client *k8s.Client) (*corev1.Service, error) {
	svcs, err := client.ClusterClient.CoreV1().Services("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	var best *corev1.Service
	bestScore := -1
	for i := range svcs.Items {
		svc := &svcs.Items[i]
		name := strings.ToLower(svc.Name)
		score := 0
		switch {
		case strings.Contains(name, "ingress") || strings.Contains(name, "nginx") || strings.Contains(name, "traefik"):
			score = 2
		case svc.Namespace == "kube-system":
			score = 1
		case svc.Spec.Type == corev1.ServiceTypeLoadBalancer:
			score = 0
		default:
			continue
		}
		if len(svc.Spec.Ports) == 0 || len(svc.Spec.Selector) == 0 {
			continue
		}
		if score > bestScore {
			best, bestScore = svc, score
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no ingress controller service found")
	}
	return best, nil
}

// ingressControllerPod resolves the Service selector to a running pod and
// the pod's ingress port (HTTPS preferred when the Service exposes it).
func ingressControllerPod(ctx context.Context, client *k8s.Client, svc *corev1.Service) (*corev1.Pod, int32, string, error) {
	selector := metav1.FormatLabelSelector(&metav1.LabelSelector{MatchLabels: svc.Spec.Selector})
	pods, err := client.ClusterClient.CoreV1().Pods(svc.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, 0, "", fmt.Errorf("list ingress pods: %w", err)
	}
	var pod *corev1.Pod
	for i := range pods.Items {
		if pods.Items[i].Status.Phase == corev1.PodRunning {
			pod = &pods.Items[i]
			break
		}
	}
	if pod == nil {
		return nil, 0, "", fmt.Errorf("no running ingress controller pod in %s", svc.Namespace)
	}

	// Prefer HTTPS so apps that force TLS still work through the relay;
	// fall back to HTTP, then the first port.
	port := svc.Spec.Ports[0]
	scheme := "http"
	for _, p := range svc.Spec.Ports {
		if p.Port == 443 || strings.EqualFold(p.Name, "https") {
			port, scheme = p, "https"
			break
		}
		if p.Port == 80 || strings.EqualFold(p.Name, "http") {
			port, scheme = p, "http"
		}
	}
	target := port.TargetPort
	if target.Type == intstr.Int && target.IntVal == 0 {
		target = intstr.FromInt32(port.Port)
	}
	if target.Type == intstr.Int {
		return pod, target.IntVal, scheme, nil
	}
	for _, c := range pod.Spec.Containers {
		for _, cp := range c.Ports {
			if cp.Name == target.StrVal {
				return pod, cp.ContainerPort, scheme, nil
			}
		}
	}
	return nil, 0, "", fmt.Errorf("ingress pod has no container port named %q", target.StrVal)
}
