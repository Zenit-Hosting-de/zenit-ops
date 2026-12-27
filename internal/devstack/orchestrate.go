package devstack

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// StartAll starts all enabled discovered and custom services in ws in topological dependency order
// and returns the updated snapshot.
func (m *Manager) StartAll(ws config.Workspace) WorkspaceServicesSnapshot {
	specs := m.mergedSpecs(ws)
	enabled := make([]ServiceSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.Disabled {
			continue
		}
		enabled = append(enabled, spec)
	}

	ordered, hasDependents := topoSortSpecs(enabled)
	readyTimeout := m.depReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = defaultDepReadyTimeout
	}

	for _, spec := range ordered {
		_, err := m.Start(ws, spec.ID)
		if err == nil && hasDependents[spec.ID] && (strings.TrimSpace(spec.HealthURL) != "" || spec.Port > 0) {
			waitForServiceReady(spec, readyTimeout)
		}
	}
	return m.Snapshot(ws)
}

// topoSortSpecs orders services so dependencies start before dependents using Kahn's algorithm
// with deterministic tie-breaking by original slice order. Cycles are broken deterministically.
func topoSortSpecs(specs []ServiceSpec) ([]ServiceSpec, map[string]bool) {
	n := len(specs)
	if n == 0 {
		return nil, map[string]bool{}
	}

	indexByID := make(map[string]int, n)
	indexByName := make(map[string]int, n)
	for i, s := range specs {
		indexByID[s.ID] = i
		lowerName := strings.ToLower(strings.TrimSpace(s.Name))
		if lowerName != "" {
			if _, exists := indexByName[lowerName]; !exists {
				indexByName[lowerName] = i
			}
		}
	}

	adj := make([][]int, n)
	inDegree := make([]int, n)
	hasDependents := make(map[string]bool)

	for i, s := range specs {
		seenDep := make(map[int]bool)
		for _, dep := range s.DependsOn {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				continue
			}
			depIdx, ok := indexByID[dep]
			if !ok {
				depIdx, ok = indexByName[strings.ToLower(dep)]
			}
			if !ok || depIdx == i || seenDep[depIdx] {
				continue
			}
			seenDep[depIdx] = true
			adj[depIdx] = append(adj[depIdx], i)
			inDegree[i]++
			hasDependents[specs[depIdx].ID] = true
		}
	}

	placed := make([]bool, n)
	ordered := make([]ServiceSpec, 0, n)

	for len(ordered) < n {
		nextIdx := -1
		for i := 0; i < n; i++ {
			if !placed[i] && inDegree[i] == 0 {
				nextIdx = i
				break
			}
		}
		// Break cycle deterministically by picking the first remaining unplaced service.
		if nextIdx == -1 {
			for i := 0; i < n; i++ {
				if !placed[i] {
					nextIdx = i
					break
				}
			}
		}
		placed[nextIdx] = true
		ordered = append(ordered, specs[nextIdx])
		for _, dependentIdx := range adj[nextIdx] {
			if inDegree[dependentIdx] > 0 {
				inDegree[dependentIdx]--
			}
		}
	}

	return ordered, hasDependents
}

func waitForServiceReady(spec ServiceSpec, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if healthURL := strings.TrimSpace(spec.HealthURL); healthURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			ok, _ := ProbeHealthURL(ctx, healthURL)
			cancel()
			if ok {
				return
			}
		} else if spec.Port > 0 {
			if ProbePort(spec.Port, 150*time.Millisecond) {
				return
			}
		} else {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// StopAll stops all running services in ws concurrently and returns the updated snapshot.
func (m *Manager) StopAll(ws config.Workspace) WorkspaceServicesSnapshot {
	m.mu.RLock()
	ids := make([]string, 0)
	for key, svc := range m.services {
		if key.wsID == ws.ID && (svc.cmd != nil || svc.restartCancel != nil || isActiveStatus(svc.status)) {
			ids = append(ids, key.serviceID)
		}
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(serviceID string) {
			defer wg.Done()
			_, _ = m.Stop(ws.ID, serviceID)
		}(id)
	}
	wg.Wait()

	return m.Snapshot(ws)
}

// StopAllGlobal stops all running managed services across all workspaces on daemon shutdown.
func (m *Manager) StopAllGlobal() {
	m.mu.RLock()
	running := make([]serviceKey, 0)
	for key, svc := range m.services {
		if svc.cmd != nil || svc.restartCancel != nil || isActiveStatus(svc.status) {
			running = append(running, key)
		}
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, key := range running {
		wg.Add(1)
		go func(k serviceKey) {
			defer wg.Done()
			_, _ = m.Stop(k.wsID, k.serviceID)
		}(key)
	}
	wg.Wait()
}
