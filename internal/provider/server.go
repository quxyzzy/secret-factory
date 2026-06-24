package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"

	"google.golang.org/grpc"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	pb "sigs.k8s.io/secrets-store-csi-driver/provider/v1alpha1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
)

type SecretFactoryProvider struct {
	pb.UnimplementedCSIDriverProviderServer
	Client      client.Client
	TrustDomain string
	FileMode    int32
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
	podNamespace := attrs["csi.storage.k8s.io/pod.namespace"]
	podSA := attrs["csi.storage.k8s.io/serviceAccount.name"]

	if bindingRef == "" {
		return nil, fmt.Errorf("secretBinding parameter is required")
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
