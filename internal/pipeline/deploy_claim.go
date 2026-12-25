package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

const (
	deployTimeout         = 20 * time.Minute
	deployRollbackTimeout = 5 * time.Minute
)

// errDeployInterrupted is the cancellation cause of deploys stopped on purpose (daemon shutdown or
// replacement by a newer deploy), as opposed to deploys that failed or timed out on their own.
var errDeployInterrupted = errors.New("Deploy abgebrochen (Server-Shutdown oder durch neuen Deploy ersetzt)")

// deployClaim marks layers of a run as being deployed. Every live deploy (manual, async, automatic
// or scheduled) holds one, so the same layer is never deployed twice in parallel and every deploy
// can be canceled on shutdown.
type deployClaim struct {
	layerIDs []string // empty = all layers
	waiting  bool     // currently waiting for MR merge / CI build (guarded by Engine.mu)
	cancel   context.CancelCauseFunc
	done     chan struct{}
	replaced []*deployClaim // canceled in favor of this claim
}

func (c *deployClaim) overlaps(layerIDs []string) bool {
	if len(c.layerIDs) == 0 || len(layerIDs) == 0 {
		return true
	}
	for _, id := range layerIDs {
		if containsStr(c.layerIDs, id) {
			return true
		}
	}
	return false
}

func normalizeDeployLayerIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" && !containsStr(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

// beginDeploy reserves the requested layers of a run. An overlapping deploy is rejected, unless
// SkipWaitForMerge is set and that deploy is still only waiting for its merge/CI build: then it is
// replaced. The caller must call release exactly once.
func (e *Engine) beginDeploy(ctx context.Context, workspaceID, runID string, opts DeployRunOptions) (deployCtx context.Context, claim *deployClaim, release func(), err error) {
	layerIDs := normalizeDeployLayerIDs(opts.LayerIDs)

	e.mu.Lock()
	defer e.mu.Unlock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != workspaceID {
		return nil, nil, nil, errors.New("pipeline run not found")
	}
	if rt.activeCount > 0 {
		return nil, nil, nil, errors.New("cannot deploy while layers are still running")
	}

	var replaced []*deployClaim
	for _, other := range e.deployClaims[runID] {
		if !other.overlaps(layerIDs) {
			continue
		}
		if !opts.SkipWaitForMerge || !other.waiting {
			return nil, nil, nil, errors.New("Für diese Ebene(n) läuft bereits ein Deploy")
		}
		replaced = append(replaced, other)
	}

	timeoutCtx, cancelTimeout := context.WithTimeout(ctx, deployTimeout)
	deployCtx, cancel := context.WithCancelCause(timeoutCtx)
	claim = &deployClaim{layerIDs: layerIDs, cancel: cancel, done: make(chan struct{})}
	for _, other := range replaced {
		other.cancel(errDeployInterrupted)
	}
	if e.deployClaims == nil {
		e.deployClaims = make(map[string][]*deployClaim)
	}
	e.deployClaims[runID] = append(e.deployClaims[runID], claim)

	claim.replaced = replaced

	release = func() {
		cancel(nil)
		cancelTimeout()
		claim.awaitReplaced() // done must imply that every replaced deploy has finished, too
		e.mu.Lock()
		remaining := make([]*deployClaim, 0, len(e.deployClaims[runID]))
		for _, c := range e.deployClaims[runID] {
			if c != claim {
				remaining = append(remaining, c)
			}
		}
		if len(remaining) == 0 {
			delete(e.deployClaims, runID)
		} else {
			e.deployClaims[runID] = remaining
		}
		e.mu.Unlock()
		close(claim.done)
	}
	return deployCtx, claim, release, nil
}

// awaitReplaced blocks until deploys canceled in favor of this one have written their final result,
// so an outdated "aborted" result can never overwrite the result of the newer deploy.
func (c *deployClaim) awaitReplaced() {
	for _, other := range c.replaced {
		<-other.done
	}
}

// hasOtherDeploys reports whether another deploy is active for the run besides own.
func (e *Engine) hasOtherDeploys(runID string, own *deployClaim) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, c := range e.deployClaims[runID] {
		if c != own {
			return true
		}
	}
	return false
}

// deployInterruptReason explains why ctx ended ("" while it is still active).
func deployInterruptReason(ctx context.Context) string {
	if ctx.Err() == nil {
		return ""
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Sprintf("Deploy-Zeitlimit (%s) überschritten", deployTimeout)
	}
	if cause := context.Cause(ctx); errors.Is(cause, errDeployInterrupted) {
		return cause.Error()
	}
	return "Deploy abgebrochen"
}

// validateDeployTemplates rejects template values that would change the meaning of the shell command
// they are inserted into. Branch names may legally contain characters such as ; $ ( ) or backticks.
func validateDeployTemplates(vars map[string]string, templates ...string) error {
	for _, tmpl := range templates {
		for name, value := range vars {
			if !strings.Contains(tmpl, "{{"+name+"}}") {
				continue
			}
			if value == "" && name == "tag" {
				return errors.New("Der Deploy-Befehl verwendet {{tag}}, aber es wurde kein Release-Tag angegeben")
			}
			if !isShellSafeDeployValue(value) {
				return fmt.Errorf("Der Wert %q für {{%s}} enthält Zeichen, die in einem Shell-Befehl nicht sicher sind", value, name)
			}
		}
	}
	return nil
}

func isShellSafeDeployValue(value string) bool {
	if strings.HasPrefix(value, "-") || strings.HasPrefix(value, "#") {
		return false
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._/+@=:,%#-", r) {
			return false
		}
	}
	return true
}

// deploySSHTarget is a deploy target resolved to exactly one SSH host or one SSH group.
type deploySSHTarget struct {
	hostID  string
	groupID string
	label   string
}

// resolveDeploySSHTarget prefers exact matches. A partial group name is only accepted when it is
// unambiguous, so "prod" never silently resolves to "non-prod" while a group "Prod" exists.
func resolveDeploySSHTarget(sshStore *sshclient.Store, target string) (deploySSHTarget, error) {
	needle := strings.TrimSpace(target)
	if needle != "" {
		for _, h := range sshStore.List() {
			if h.ID == needle || strings.EqualFold(strings.TrimSpace(h.Name), needle) || strings.EqualFold(strings.TrimSpace(h.Host), needle) {
				label := h.Name
				if label == "" {
					label = h.Host
				}
				return deploySSHTarget{hostID: h.ID, label: label}, nil
			}
		}
		groups := sshStore.ListGroups()
		for _, g := range groups {
			if g.ID == needle || strings.EqualFold(strings.TrimSpace(g.Name), needle) {
				return deploySSHTarget{groupID: g.ID, label: g.Name}, nil
			}
		}
		var partial []deploySSHTarget
		var names []string
		for _, g := range groups {
			if strings.Contains(strings.ToLower(g.Name), strings.ToLower(needle)) {
				partial = append(partial, deploySSHTarget{groupID: g.ID, label: g.Name})
				names = append(names, g.Name)
			}
		}
		if len(partial) == 1 {
			return partial[0], nil
		}
		if len(partial) > 1 {
			return deploySSHTarget{label: needle}, fmt.Errorf("SSH-Ziel %q ist mehrdeutig (passende Gruppen: %s) — bitte den vollständigen Namen angeben", target, strings.Join(names, ", "))
		}
	}
	return deploySSHTarget{label: needle}, fmt.Errorf("SSH-Ziel %q nicht in SSH-Hosts oder -Gruppen gefunden (bitte unter /ssh anlegen)", target)
}
