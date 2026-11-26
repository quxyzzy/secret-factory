package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/grpc"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	pb "sigs.k8s.io/secrets-store-csi-driver/provider/v1alpha1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/bao"
	"github.com/quxyzzy/secret-factory/internal/config"
	corev1 "k8s.io/api/core/v1"
)

type SecretFactoryProvider struct {
	pb.UnimplementedCSIDriverProviderServer
	Client      client.Client
	TrustDomain string
	FileMode    int32
	Config      *config.Config
}

func (s *SecretFactoryProvider) Version(ctx context.Context, req *pb.VersionRequest) (*pb.VersionResponse, error) {
	return &pb.VersionResponse{
		Version:        req.Version,
		RuntimeName:    "secretfactory",
		RuntimeVersion: "0.3.0",
	}, nil
}

func (s *SecretFactoryProvider) Mount(ctx context.Context, req *pb.MountRequest) (*pb.MountResponse, error) {
	logger := ctrl.LoggerFrom(ctx)

	// 1. Parse attributes from SecretProviderClass parameters
	var attrs map[string]string
	if err := json.Unmarshal([]byte(req.Attributes), &attrs); err != nil {
		return nil, fmt.Errorf("failed to parse attributes: %w", err)
	}

	bindingRef := attrs["secretBinding"] // "namespace/name" format
	baoPath := attrs["baoPath"]
	baoKey := attrs["baoKey"]
	podNamespace := attrs["csi.storage.k8s.io/pod.namespace"]
	podSA := attrs["csi.storage.k8s.io/serviceAccount.name"]

	// Live-from-Bao mode: fetch directly from OpenBao using the pod's SA token.
	// SecretProviderClass params: baoPath + baoKey (+ optional outputFile).
	// Fails closed per request: no config, no role mapping, or a denied path
	// all refuse the mount without touching Bao.
	if baoPath != "" {
		if baoKey == "" {
			return nil, fmt.Errorf("baoKey parameter is required when baoPath is set")
		}
		if s.Config == nil {
			return nil, fmt.Errorf("bao mode: no provider config loaded")
		}
		if podNamespace == "" {
			return nil, fmt.Errorf("bao mode: pod namespace not provided")
		}
		role, ok := s.Config.ProviderBaoRole(podNamespace)
		if !ok || role == "" {
			return nil, fmt.Errorf("bao mode: no bao role mapped for namespace %q", podNamespace)
		}
		if !s.Config.Policy.BaoPathAllowed(podNamespace, baoPath) {
			return nil, fmt.Errorf("bao mode: path %q denied by policy for namespace %q", baoPath, podNamespace)
		}
		outputFile := attrs["outputFile"]
		if outputFile == "" {
			outputFile = baoKey
		}
		if !filepath.IsLocal(outputFile) || strings.Contains(outputFile, "/") {
			return nil, fmt.Errorf("bao mode: invalid outputFile %q", outputFile)
		}
		podToken, err := extractSAToken(attrs["csi.storage.k8s.io/serviceAccount.tokens"], "vault")
		if err != nil {
			return nil, fmt.Errorf("bao mode: extract pod SA token: %w", err)
		}
		session := bao.NewSessionWithJWT(s.Config.Bao, role, podToken)
		defer session.Close(ctx)
		data, err := session.Read(ctx, baoPath)
		if err != nil {
			return nil, fmt.Errorf("bao mode: fetch %s[%s]: %w", baoPath, baoKey, err)
		}
		val, err := bao.Field(data, baoKey)
		if err != nil {
			return nil, fmt.Errorf("bao mode: fetch %s[%s]: %w", baoPath, baoKey, err)
		}
		fileMode := s.FileMode
		if fileMode == 0 {
			fileMode = 0400
		}
		mountsTotal.WithLabelValues("success").Inc()
		logger.Info("bao mount successful", "path", baoPath, "key", baoKey)
		return &pb.MountResponse{
			ObjectVersion: []*pb.ObjectVersion{{Id: baoPath, Version: "live"}},
			Files:         []*pb.File{{Path: outputFile, Mode: fileMode, Contents: []byte(val)}},
		}, nil
	}

	if bindingRef == "" {
		return nil, fmt.Errorf("secretBinding parameter is required (or use baoPath for live-from-Bao mode)")
	}

	// 2. Construct SPIFFE ID from pod metadata
	spiffeID := fmt.Sprintf("spiffe://%s/ns/%s/sa/%s", s.TrustDomain, podNamespace, podSA)
	logger.Info("mount request", "spiffeID", spiffeID, "binding", bindingRef)

	// 3. Parse binding reference (namespace/name)
	bindingNS, bindingName, err := parseNamespacedName(bindingRef)
	if err != nil {
		return nil, fmt.Errorf("invalid secretBinding reference %q: %w", bindingRef, err)
	}

	// 4. Fetch SecretBinding
	var binding secretfactoryv1alpha1.SecretBinding
	if err := s.Client.Get(ctx, types.NamespacedName{
		Name:      bindingName,
		Namespace: bindingNS,
	}, &binding); err != nil {
		return nil, fmt.Errorf("failed to get SecretBinding %s/%s: %w", bindingNS, bindingName, err)
	}

	// 5. Validate SPIFFE ID against access policy
	if !isAllowed(spiffeID, binding.Spec.AccessPolicy.AllowedSPIFFEIDs) {
		logger.Info("access denied", "spiffeID", spiffeID, "binding", bindingRef, "event", "security")
		mountsTotal.WithLabelValues("denied").Inc()
		return &pb.MountResponse{
			Error: &pb.Error{Code: "PermissionDenied"},
		}, nil
	}

	// 6. Fetch the referenced Secret
	var secret corev1.Secret
	if err := s.Client.Get(ctx, types.NamespacedName{
		Name:      binding.Spec.SecretRef.Name,
		Namespace: binding.Namespace,
	}, &secret); err != nil {
		return nil, fmt.Errorf("failed to get Secret %s/%s: %w", binding.Namespace, binding.Spec.SecretRef.Name, err)
	}

	// 7. Filter keys if specified
	secretData := secret.Data
	if len(binding.Spec.SecretRef.Keys) > 0 {
		filtered := make(map[string][]byte)
		for _, key := range binding.Spec.SecretRef.Keys {
			if val, ok := secret.Data[key]; ok {
				filtered[key] = val
			}
		}
		secretData = filtered
	}

	// 8. Build file response
	fileMode := s.FileMode
	if fileMode == 0 {
		fileMode = 0400
	}

	var files []*pb.File
	for key, value := range secretData {
		files = append(files, &pb.File{
			Path:     key,
			Mode:     fileMode,
			Contents: value,
		})
	}

	mountsTotal.WithLabelValues("success").Inc()
	logger.Info("mount successful", "spiffeID", spiffeID, "files", len(files))
	return &pb.MountResponse{
		ObjectVersion: []*pb.ObjectVersion{{
			Id:      binding.Spec.SecretRef.Name,
			Version: secret.ResourceVersion,
		}},
		Files: files,
	}, nil
}

func isAllowed(spiffeID string, allowedIDs []string) bool {
	for _, allowed := range allowedIDs {
		if spiffeID == allowed {
			return true
		}
	}
	return false
}

// extractSAToken parses the CSI serviceaccount.tokens JSON and returns the token
// for the given audience. The JSON format is:
// {"<audience>": {"token": "...", "expirationTimestamp": "..."}}
func extractSAToken(tokensJSON, audience string) (string, error) {
	if tokensJSON == "" {
		return "", fmt.Errorf("serviceaccount.tokens not provided by CSI driver")
	}
	var tokens map[string]struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(tokensJSON), &tokens); err != nil {
		return "", fmt.Errorf("parse tokens JSON: %w", err)
	}
	entry, ok := tokens[audience]
	if !ok {
		return "", fmt.Errorf("no token for audience %q in serviceaccount.tokens", audience)
	}
	if entry.Token == "" {
		return "", fmt.Errorf("empty token for audience %q", audience)
	}
	return entry.Token, nil
}

func parseNamespacedName(ref string) (namespace, name string, err error) {
	for i := range ref {
		if ref[i] == '/' {
			return ref[:i], ref[i+1:], nil
		}
	}
	return "", "", fmt.Errorf("expected namespace/name format")
}

// Serve starts the gRPC server on the given Unix socket path.
func Serve(socketPath string, provider *SecretFactoryProvider) error {
	// Remove existing socket file
	os.Remove(socketPath)

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", socketPath, err)
	}

	server := grpc.NewServer()
	pb.RegisterCSIDriverProviderServer(server, provider)

	return server.Serve(listener)
}
