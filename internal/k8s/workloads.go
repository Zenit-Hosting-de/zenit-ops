package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	maxScaleReplicas = 1000
)

// ListWorkloads lists Deployments, Services, and Ingresses in namespace (or all namespaces when "" / "_all").
func (s *Service) ListWorkloads(ctx context.Context, namespace string) (WorkloadList, error) {
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return WorkloadList{}, err
	}
	args := []string{}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	} else {
		args = append(args, "--all-namespaces")
	}
	args = append(args, "get", "deployments,services,ingresses", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return WorkloadList{}, err
	}
	return parseWorkloadsJSON(ns, out)
}

func parseWorkloadsJSON(namespace, raw string) (WorkloadList, error) {
	wl := WorkloadList{
		Namespace:   namespace,
		Deployments: []DeploymentInfo{},
		Services:    []ServiceInfo{},
		Ingresses:   []IngressInfo{},
	}
	if strings.TrimSpace(raw) == "" {
		return wl, nil
	}

	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return WorkloadList{}, err
	}

	for _, itemRaw := range list.Items {
		var meta struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(itemRaw, &meta); err != nil {
			continue
		}

		switch meta.Kind {
		case "Deployment":
			var dep struct {
				Spec struct {
					Replicas *int `json:"replicas"`
				} `json:"spec"`
				Status struct {
					ReadyReplicas     int `json:"readyReplicas"`
					AvailableReplicas int `json:"availableReplicas"`
					UpdatedReplicas   int `json:"updatedReplicas"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &dep) == nil {
				desired := 1
				if dep.Spec.Replicas != nil {
					desired = *dep.Spec.Replicas
				}
				wl.Deployments = append(wl.Deployments, DeploymentInfo{
					Name:      meta.Metadata.Name,
					Namespace: meta.Metadata.Namespace,
					Ready:     dep.Status.ReadyReplicas,
					Desired:   desired,
					Available: dep.Status.AvailableReplicas,
					Updated:   dep.Status.UpdatedReplicas,
					CreatedAt: meta.Metadata.CreationTimestamp,
				})
			}

		case "Service":
			var svc struct {
				Spec struct {
					Type        string   `json:"type"`
					ClusterIP   string   `json:"clusterIP"`
					ExternalIPs []string `json:"externalIPs"`
					Ports       []struct {
						Port       int    `json:"port"`
						TargetPort any    `json:"targetPort"`
						Protocol   string `json:"protocol"`
					} `json:"ports"`
				} `json:"spec"`
				Status struct {
					LoadBalancer struct {
						Ingress []struct {
							IP       string `json:"ip"`
							Hostname string `json:"hostname"`
						} `json:"ingress"`
					} `json:"loadBalancer"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &svc) == nil {
				extIPs := append([]string(nil), svc.Spec.ExternalIPs...)
				for _, ing := range svc.Status.LoadBalancer.Ingress {
					if ing.IP != "" {
						extIPs = append(extIPs, ing.IP)
					} else if ing.Hostname != "" {
						extIPs = append(extIPs, ing.Hostname)
					}
				}
				ports := make([]string, 0, len(svc.Spec.Ports))
				for _, p := range svc.Spec.Ports {
					proto := p.Protocol
					if proto == "" {
						proto = "TCP"
					}
					ports = append(ports, fmt.Sprintf("%d/%s", p.Port, proto))
				}
				wl.Services = append(wl.Services, ServiceInfo{
					Name:       meta.Metadata.Name,
					Namespace:  meta.Metadata.Namespace,
					Type:       svc.Spec.Type,
					ClusterIP:  svc.Spec.ClusterIP,
					ExternalIP: strings.Join(extIPs, ","),
					Ports:      ports,
					CreatedAt:  meta.Metadata.CreationTimestamp,
				})
			}

		case "Ingress":
			var ing struct {
				Spec struct {
					IngressClassName string `json:"ingressClassName"`
					Rules            []struct {
						Host string `json:"host"`
					} `json:"rules"`
				} `json:"spec"`
				Status struct {
					LoadBalancer struct {
						Ingress []struct {
							IP       string `json:"ip"`
							Hostname string `json:"hostname"`
						} `json:"ingress"`
					} `json:"loadBalancer"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &ing) == nil {
				hosts := make([]string, 0, len(ing.Spec.Rules))
				for _, r := range ing.Spec.Rules {
					if r.Host != "" {
						hosts = append(hosts, r.Host)
					}
				}
				addrs := make([]string, 0, len(ing.Status.LoadBalancer.Ingress))
				for _, lb := range ing.Status.LoadBalancer.Ingress {
					if lb.IP != "" {
						addrs = append(addrs, lb.IP)
					} else if lb.Hostname != "" {
						addrs = append(addrs, lb.Hostname)
					}
				}
				wl.Ingresses = append(wl.Ingresses, IngressInfo{
					Name:      meta.Metadata.Name,
					Namespace: meta.Metadata.Namespace,
					ClassName: ing.Spec.IngressClassName,
					Hosts:     hosts,
					Addresses: addrs,
					CreatedAt: meta.Metadata.CreationTimestamp,
				})
			}
		}
	}

	return wl, nil
}

// DescribeResource runs `kubectl describe <kind> <name>` with strict input validation.
func (s *Service) DescribeResource(ctx context.Context, kind, namespace, name string) (string, error) {
	k, err := validateKubeKind(kind)
	if err != nil {
		return "", err
	}
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	resName, err := validateKubeResourceName("resource name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" && k != "node" && k != "namespace" && k != "persistentvolume" {
		args = append(args, "-n", ns)
	}
	args = append(args, "describe", k, resName)
	return s.runKubectl(ctx, args...)
}

// GetResourceYAML runs `kubectl get <kind> <name> -o yaml` with strict input validation
// (blocking raw Secrets to prevent accidental secret exfiltration).
func (s *Service) GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error) {
	k, err := validateKubeKind(kind)
	if err != nil {
		return "", err
	}
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	resName, err := validateKubeResourceName("resource name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" && k != "node" && k != "namespace" && k != "persistentvolume" {
		args = append(args, "-n", ns)
	}
	args = append(args, "get", k, resName, "-o", "yaml")
	return s.runKubectl(ctx, args...)
}

// RolloutRestartDeployment triggers a rolling restart on a Deployment (`kubectl rollout restart deployment/<name>`).
func (s *Service) RolloutRestartDeployment(ctx context.Context, namespace, name string) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	depName, err := validateKubeResourceName("deployment name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "rollout", "restart", "deployment/"+depName)
	return s.runKubectl(ctx, args...)
}

// ScaleDeployment scales a Deployment to replicas (`kubectl scale deployment/<name> --replicas=<n>`).
func (s *Service) ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	depName, err := validateKubeResourceName("deployment name", name)
	if err != nil {
		return "", err
	}
	if replicas < 0 || replicas > maxScaleReplicas {
		return "", &KubectlError{Message: fmt.Sprintf("invalid replicas %d (must be between 0 and %d)", replicas, maxScaleReplicas)}
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "scale", "deployment/"+depName, "--replicas="+strconv.Itoa(replicas))
	return s.runKubectl(ctx, args...)
}

// DeletePod deletes a Pod (`kubectl delete pod <name>`).
func (s *Service) DeletePod(ctx context.Context, namespace, name string) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	podName, err := validateKubeResourceName("pod name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "delete", "pod", podName)
	return s.runKubectl(ctx, args...)
}
