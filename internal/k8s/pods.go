package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Pods queries pod status in a given context and namespace via kubectl.
func (s *Service) Pods(ctx context.Context, kubeContext, namespace string) ([]PodInfo, error) {
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return []PodInfo{}, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return []PodInfo{}, err
	}
	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	} else {
		args = append(args, "--all-namespaces")
	}
	args = append(args, "get", "pods", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return []PodInfo{}, err
	}

	return parsePodsJSON(out)
}

type rawContainerState struct {
	Waiting *struct {
		Reason  string `json:"reason"`
		Message string `json:"message"`
	} `json:"waiting"`
	Terminated *struct {
		Reason   string `json:"reason"`
		ExitCode int    `json:"exitCode"`
	} `json:"terminated"`
	Running *struct {
		StartedAt string `json:"startedAt"`
	} `json:"running"`
}

type rawContainerStatus struct {
	Name                 string            `json:"name"`
	Ready                bool              `json:"ready"`
	RestartCount         int               `json:"restartCount"`
	State                rawContainerState `json:"state"`
	LastTerminationState rawContainerState `json:"lastState"`
}

func parsePodsJSON(out string) ([]PodInfo, error) {
	var resp struct {
		Items []struct {
			Metadata struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
				DeletionTimestamp string `json:"deletionTimestamp"`
			} `json:"metadata"`
			Spec struct {
				NodeName   string `json:"nodeName"`
				Containers []struct {
					Name string `json:"name"`
				} `json:"containers"`
			} `json:"spec"`
			Status struct {
				Phase                 string               `json:"phase"`
				Reason                string               `json:"reason"`
				InitContainerStatuses []rawContainerStatus `json:"initContainerStatuses"`
				ContainerStatuses     []rawContainerStatus `json:"containerStatuses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return []PodInfo{}, err
	}

	pods := make([]PodInfo, 0, len(resp.Items))
	for _, it := range resp.Items {
		ready := 0
		restarts := 0
		containers := make([]string, 0, len(it.Spec.Containers)+len(it.Status.ContainerStatuses))
		seenContainers := make(map[string]bool)
		for _, c := range it.Spec.Containers {
			if c.Name != "" && !seenContainers[c.Name] {
				seenContainers[c.Name] = true
				containers = append(containers, c.Name)
			}
		}
		for _, cs := range it.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
			restarts += cs.RestartCount
			if cs.Name != "" && !seenContainers[cs.Name] {
				seenContainers[cs.Name] = true
				containers = append(containers, cs.Name)
			}
		}

		total := len(it.Spec.Containers)
		if total == 0 {
			total = len(it.Status.ContainerStatuses)
		}

		phase := derivePodStatus(
			it.Metadata.DeletionTimestamp,
			it.Status.Phase,
			it.Status.Reason,
			it.Status.InitContainerStatuses,
			it.Status.ContainerStatuses,
		)

		pods = append(pods, PodInfo{
			Name:       it.Metadata.Name,
			Namespace:  it.Metadata.Namespace,
			Phase:      phase,
			Ready:      formatReady(ready, total),
			Restarts:   restarts,
			Node:       it.Spec.NodeName,
			CreatedAt:  it.Metadata.CreationTimestamp,
			Containers: containers,
		})
	}
	return pods, nil
}

// derivePodStatus replicates kubectl's rich pod status resolution:
// DeletionTimestamp -> Terminating, InitContainer failures, Waiting.Reason (CrashLoopBackOff,
// ImagePullBackOff, ErrImagePull, CreateContainerConfigError), Terminated.Reason (OOMKilled, Error, Completed).
func derivePodStatus(deletionTS, phase, statusReason string, initStatuses, containerStatuses []rawContainerStatus) string {
	reason := strings.TrimSpace(phase)
	if r := strings.TrimSpace(statusReason); r != "" {
		reason = r
	}

	// 1. Check init containers first (matching kubectl printer semantics).
	for i, ics := range initStatuses {
		if ics.State.Terminated != nil {
			if ics.State.Terminated.ExitCode == 0 {
				continue
			}
			if r := strings.TrimSpace(ics.State.Terminated.Reason); r != "" {
				reason = "Init:" + r
			} else {
				reason = fmt.Sprintf("Init:ExitCode:%d", ics.State.Terminated.ExitCode)
			}
			break
		}
		if ics.State.Waiting != nil {
			if r := strings.TrimSpace(ics.State.Waiting.Reason); r != "" && r != "PodInitializing" {
				reason = "Init:" + r
				break
			}
		}
		if ics.State.Running != nil || ics.State.Waiting != nil {
			reason = fmt.Sprintf("Init:%d/%d", i, len(initStatuses))
			break
		}
	}

	// 2. Check regular container states; prioritize concrete waiting/terminated failure reasons.
	hasRunning := false
	failureReason := ""
	terminatedReason := ""
	for _, cs := range containerStatuses {
		if cs.State.Running != nil {
			hasRunning = true
		}
		if cs.State.Waiting != nil {
			if r := strings.TrimSpace(cs.State.Waiting.Reason); r != "" {
				failureReason = r
			}
		} else if cs.State.Terminated != nil {
			r := strings.TrimSpace(cs.State.Terminated.Reason)
			if r == "" && cs.State.Terminated.ExitCode != 0 {
				r = fmt.Sprintf("ExitCode:%d", cs.State.Terminated.ExitCode)
			}
			if r != "" {
				if cs.State.Terminated.ExitCode != 0 || r == "OOMKilled" || r == "Error" {
					failureReason = r
				} else {
					terminatedReason = r
				}
			}
		} else if !cs.Ready && cs.LastTerminationState.Terminated != nil {
			if r := strings.TrimSpace(cs.LastTerminationState.Terminated.Reason); r == "OOMKilled" && failureReason == "" {
				failureReason = r
			}
		}
	}

	if failureReason != "" {
		reason = failureReason
	} else if !hasRunning && terminatedReason != "" {
		reason = terminatedReason
	}

	// 3. A pod marked for deletion is always shown as Terminating (unless NodeLost).
	if strings.TrimSpace(deletionTS) != "" && reason != "NodeLost" {
		return "Terminating"
	}
	return reason
}

const (
	defaultPodLogTail = 150
	minPodLogTail     = 10
	maxPodLogTail     = 1000
)

func clampTailLines(tailLines int) int {
	if tailLines <= 0 {
		return defaultPodLogTail
	}
	if tailLines < minPodLogTail {
		return minPodLogTail
	}
	if tailLines > maxPodLogTail {
		return maxPodLogTail
	}
	return tailLines
}

func buildPodLogsArgs(kubeContext, namespace, podName string, tailLines int) ([]string, error) {
	return buildPodLogsArgsWithOptions(kubeContext, namespace, podName, "", tailLines, false)
}

func buildPodLogsArgsWithOptions(kubeContext, namespace, podName, container string, tailLines int, previous bool) ([]string, error) {
	pod, err := validateKubeResourceName("pod name", podName)
	if err != nil {
		return nil, err
	}
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return nil, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return nil, err
	}

	containerName := strings.TrimSpace(container)
	if containerName != "" {
		containerName, err = validateKubeResourceName("container", containerName)
		if err != nil {
			return nil, err
		}
	}

	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	}
	args = append(
		args,
		"logs",
		pod,
		fmt.Sprintf("--tail=%d", clampTailLines(tailLines)),
	)
	if containerName != "" {
		args = append(args, "-c", containerName)
	} else {
		args = append(args, "--all-containers=true", "--prefix=true")
	}
	if previous {
		args = append(args, "--previous")
	}
	return args, nil
}

func buildPodEventsArgs(kubeContext, namespace, podName string) ([]string, error) {
	return buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".lastTimestamp")
}

func buildPodEventsArgsWithSort(kubeContext, namespace, podName, sortBy string) ([]string, error) {
	pod, err := validateKubeResourceName("pod name", podName)
	if err != nil {
		return nil, err
	}
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return nil, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return nil, err
	}

	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	}
	args = append(
		args,
		"get",
		"events",
		"--field-selector",
		"involvedObject.name="+pod+",involvedObject.kind=Pod",
	)
	if sortBy != "" {
		args = append(args, "--sort-by="+sortBy)
	}
	return args, nil
}

// PodLogs fetches recent read-only logs across all containers of a pod via kubectl.
func (s *Service) PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error) {
	return s.PodLogsForContextWithOptions(ctx, kubeContext, namespace, podName, "", tailLines, false)
}

// PodLogsWithOptions fetches pod logs with optional container targeting (-c), previous container
// logs (--previous), and prefixed multi-container output (--all-containers=true --prefix=true).
func (s *Service) PodLogsWithOptions(ctx context.Context, namespace, pod, container string, tail int, previous bool) (string, error) {
	return s.PodLogsForContextWithOptions(ctx, "", namespace, pod, container, tail, previous)
}

// PodLogsForContextWithOptions fetches pod logs for an explicit kubeContext with container/previous options.
func (s *Service) PodLogsForContextWithOptions(ctx context.Context, kubeContext, namespace, pod, container string, tail int, previous bool) (string, error) {
	args, err := buildPodLogsArgsWithOptions(kubeContext, namespace, pod, container, tail, previous)
	if err != nil {
		return "", err
	}
	return s.runKubectl(ctx, args...)
}

// PodEvents fetches read-only Kubernetes events associated with a Pod (involvedObject.kind=Pod)
// sorted by lastTimestamp, automatically falling back to creationTimestamp or unsorted output
// when events.k8s.io/v1 entries omit lastTimestamp.
func (s *Service) PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error) {
	args, err := buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".lastTimestamp")
	if err != nil {
		return "", err
	}
	out, err := s.runKubectl(ctx, args...)
	if err == nil {
		return out, nil
	}
	if ctx != nil && ctx.Err() != nil {
		return "", err
	}
	if !isKubectlSortError(err) {
		return "", err
	}

	// Fallback 1: creationTimestamp exists on all Kubernetes Event objects.
	fallback1, err1 := buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".metadata.creationTimestamp")
	if err1 == nil {
		if out1, runErr1 := s.runKubectl(ctx, fallback1...); runErr1 == nil {
			return out1, nil
		} else if !isKubectlSortError(runErr1) {
			return "", runErr1
		}
	}

	// Fallback 2: unsorted query.
	fallback2, err2 := buildPodEventsArgsWithSort(kubeContext, namespace, podName, "")
	if err2 != nil {
		return "", err
	}
	return s.runKubectl(ctx, fallback2...)
}

func isKubectlSortError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sort-by") ||
		strings.Contains(msg, "lasttimestamp") ||
		strings.Contains(msg, "creationtimestamp") ||
		strings.Contains(msg, "jsonpath") ||
		strings.Contains(msg, "cannot sort") ||
		strings.Contains(msg, "field is not found")
}

func formatReady(ready, total int) string {
	return fmt.Sprintf("%d/%d", ready, total)
}
