package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

// --- SSH Host Operations (Key-only) ---

func (s *Server) handleListSSHHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hosts": s.deps.SSH.List()})
}

func (s *Server) handleAddSSHHost(w http.ResponseWriter, r *http.Request) {
	// Strictly decode only allowed fields (never accept passwords)
	var body struct {
		Name        string   `json:"name"`
		Host        string   `json:"host"`
		Port        int      `json:"port"`
		User        string   `json:"user"`
		KeyID       string   `json:"keyId"`
		KeyPath     string   `json:"keyPath"`
		GroupIDs    []string `json:"groupIds"`
		Description string   `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	h, err := s.deps.SSH.Add(sshclient.Host{
		Name:        body.Name,
		Host:        body.Host,
		Port:        body.Port,
		User:        body.User,
		KeyID:       body.KeyID,
		KeyPath:     body.KeyPath,
		GroupIDs:    body.GroupIDs,
		Description: body.Description,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, h)
}

func (s *Server) handleDeleteSSHHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if err := s.deps.SSH.Delete(hostID); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": hostID})
}

func (s *Server) handleSSHTerminalWS(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	s.deps.SSH.HandleTerminalWS(w, r, hostID)
}

func (s *Server) handleUpdateSSHHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	// Strictly decode only allowed fields (never accept passwords)
	var body struct {
		Name        string   `json:"name"`
		Host        string   `json:"host"`
		Port        int      `json:"port"`
		User        string   `json:"user"`
		KeyID       string   `json:"keyId"`
		KeyPath     string   `json:"keyPath"`
		GroupIDs    []string `json:"groupIds"`
		Description string   `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	updated, err := s.deps.SSH.UpdateHost(hostID, sshclient.Host{
		Name:        body.Name,
		Host:        body.Host,
		Port:        body.Port,
		User:        body.User,
		KeyID:       body.KeyID,
		KeyPath:     body.KeyPath,
		GroupIDs:    body.GroupIDs,
		Description: body.Description,
	})
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleTestSSHHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if _, ok := s.deps.SSH.Get(hostID); !ok {
		writeErr(w, http.StatusNotFound, "ssh host not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res := s.deps.SSH.TestHost(ctx, hostID)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExecSSHHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if _, ok := s.deps.SSH.Get(hostID); !ok {
		writeErr(w, http.StatusNotFound, "ssh host not found")
		return
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cmd := strings.TrimSpace(body.Command)
	if cmd == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res := s.deps.SSH.ExecOnHost(ctx, hostID, cmd)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleResetSSHHostKey(w http.ResponseWriter, r *http.Request) {
	if s.deps.SSH == nil {
		writeErr(w, http.StatusServiceUnavailable, "ssh store not configured")
		return
	}
	hostID := strings.TrimSpace(r.PathValue("hostId"))
	if hostID == "" {
		writeErr(w, http.StatusBadRequest, "hostId is required")
		return
	}
	if err := s.deps.SSH.ResetHostKey(hostID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reset":  true,
		"hostId": hostID,
	})
}

// --- SSH Key Vault ---

func (s *Server) handleListSSHKeys(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"keys": s.deps.SSH.ListKeys()})
}

func (s *Server) handleDiscoverSSHKeys(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"keys": sshclient.DiscoverLocalKeys()})
}

func (s *Server) handleGenerateSSHKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string `json:"name"`
		Comment        string `json:"comment"`
		Passphrase     string `json:"passphrase"`
		SavePassphrase bool   `json:"savePassphrase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	key, err := s.deps.SSH.GenerateEd25519KeyWithPassphrase(body.Name, body.Comment, body.Passphrase, body.SavePassphrase)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, key)
}

func (s *Server) handleImportSSHKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string `json:"name"`
		PrivateKey     string `json:"privateKey"`
		PrivateKeyPath string `json:"privateKeyPath"`
		Passphrase     string `json:"passphrase"`
		SavePassphrase bool   `json:"savePassphrase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	key, err := s.deps.SSH.ImportKeyWithPassphrase(body.Name, body.PrivateKey, body.PrivateKeyPath, body.Passphrase, body.SavePassphrase)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, key)
}

func (s *Server) handleAssignSSHKeyToHosts(w http.ResponseWriter, r *http.Request) {
	keyID := strings.TrimSpace(r.PathValue("keyId"))
	var body struct {
		HostIDs []string `json:"hostIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	updated, err := s.deps.SSH.AssignKeyToHosts(keyID, body.HostIDs)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keyId":   keyID,
		"updated": updated,
		"count":   len(updated),
	})
}

func (s *Server) handleUnlockSSHKey(w http.ResponseWriter, r *http.Request) {
	keyID := strings.TrimSpace(r.PathValue("keyId"))
	var body struct {
		Passphrase     string `json:"passphrase"`
		Remember       bool   `json:"remember"`
		SavePassphrase bool   `json:"savePassphrase"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	remember := body.Remember || body.SavePassphrase
	if err := s.deps.SSH.UnlockKeyWithOptions(keyID, body.Passphrase, remember); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keyId":              keyID,
		"unlocked":           true,
		"hasSavedPassphrase": s.deps.SSH.HasSavedPassphrase(keyID),
	})
}

func (s *Server) handleLockSSHKey(w http.ResponseWriter, r *http.Request) {
	keyID := strings.TrimSpace(r.PathValue("keyId"))
	var body struct {
		ForgetPassphrase bool `json:"forgetPassphrase"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if err := s.deps.SSH.LockKeyWithOptions(keyID, body.ForgetPassphrase); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keyId":              keyID,
		"unlocked":           false,
		"hasSavedPassphrase": s.deps.SSH.HasSavedPassphrase(keyID),
	})
}

func (s *Server) handleDeleteSSHKeyPassphrase(w http.ResponseWriter, r *http.Request) {
	keyID := strings.TrimSpace(r.PathValue("keyId"))
	if err := s.deps.SSH.DeleteKeyPassphrase(keyID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keyId":              keyID,
		"unlocked":           false,
		"hasSavedPassphrase": false,
	})
}

func (s *Server) handleDeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	keyID := r.PathValue("keyId")
	if err := s.deps.SSH.DeleteKey(keyID); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": keyID})
}

// --- SSH Groups & Parallel Multi-Host Execution ---

func (s *Server) handleListSSHGroups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"groups": s.deps.SSH.ListGroups()})
}

func (s *Server) handleCreateSSHGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		DefaultKeyID    string   `json:"defaultKeyId"`
		HostIDs         []string `json:"hostIds"`
		AccessMode      string   `json:"accessMode"`
		AllowedCommands []string `json:"allowedCommands"`
		BlockedCommands []string `json:"blockedCommands"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	grp, err := s.deps.SSH.UpsertGroup(sshclient.SSHGroup{
		Name:            body.Name,
		Description:     body.Description,
		DefaultKeyID:    body.DefaultKeyID,
		HostIDs:         body.HostIDs,
		AccessMode:      body.AccessMode,
		AllowedCommands: body.AllowedCommands,
		BlockedCommands: body.BlockedCommands,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, grp)
}

func (s *Server) handleUpdateSSHGroup(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("groupId")
	if _, ok := s.deps.SSH.GetGroup(groupID); !ok {
		writeErr(w, http.StatusNotFound, "ssh group not found")
		return
	}
	var body struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		DefaultKeyID    string   `json:"defaultKeyId"`
		HostIDs         []string `json:"hostIds"`
		AccessMode      string   `json:"accessMode"`
		AllowedCommands []string `json:"allowedCommands"`
		BlockedCommands []string `json:"blockedCommands"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	grp, err := s.deps.SSH.UpsertGroup(sshclient.SSHGroup{
		ID:              groupID,
		Name:            body.Name,
		Description:     body.Description,
		DefaultKeyID:    body.DefaultKeyID,
		HostIDs:         body.HostIDs,
		AccessMode:      body.AccessMode,
		AllowedCommands: body.AllowedCommands,
		BlockedCommands: body.BlockedCommands,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, grp)
}

func (s *Server) handleDeleteSSHGroup(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("groupId")
	if err := s.deps.SSH.DeleteGroup(groupID); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": groupID})
}

func (s *Server) handleExecSSHGroup(w http.ResponseWriter, r *http.Request) {
	groupID := r.PathValue("groupId")
	grp, ok := s.deps.SSH.GetGroup(groupID)
	if !ok {
		writeErr(w, http.StatusNotFound, "ssh group not found")
		return
	}
	var body struct {
		Command string `json:"command"`
		HostID  string `json:"hostId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cmd := strings.TrimSpace(body.Command)
	if cmd == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	if err := sshclient.CheckGroupCommandAllowed(grp, cmd); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	results, err := s.deps.SSH.ExecOnGroup(ctx, groupID, strings.TrimSpace(body.HostID), cmd)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// --- Workspace & Agent-Scoped SSH Access ---

func (s *Server) handleSetWorkspaceSSHGroups(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		SSHGroups []string `json:"sshGroups"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	updated, err := s.deps.Store.SetWorkspaceSSHGroups(id, body.SSHGroups)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: id,
			Provider:    "zenit-ops",
			AgentName:   "ssh-access",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Workspace SSH-Gruppen aktualisiert (%d freigegeben).", len(updated)),
			Data:        map[string]any{"sshGroups": updated},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sshGroups": updated})
}

func (s *Server) handleAgentSSHExec(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	layerID := strings.TrimSpace(r.PathValue("layerId"))

	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		GroupID string `json:"groupId"`
		HostID  string `json:"hostId"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	groupID := strings.TrimSpace(body.GroupID)
	hostID := strings.TrimSpace(body.HostID)
	cmd := strings.TrimSpace(body.Command)
	if groupID == "" || cmd == "" {
		writeErr(w, http.StatusBadRequest, "groupId and command are required")
		return
	}

	agentName := "agent:workspace"
	allowedGroups := ws.SSHGroups
	if layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, "layer not found")
			return
		}
		agentName = "agent:" + layer.ID
		// If the layer defines explicit SSHGroups, enforce them strictly so e.g. frontend
		// cannot touch daemon SSH groups. Otherwise fall back to workspace SSHGroups.
		if len(layer.SSHGroups) > 0 {
			allowedGroups = layer.SSHGroups
		} else {
			allowedGroups = ws.SSHGroups
		}
	}

	publishAudit := func(msg string, data map[string]any) {
		if s.deps.Bus == nil {
			return
		}
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "ssh",
			AgentName:   agentName,
			Type:        bus.EventToolCall,
			Message:     msg,
			Data:        data,
		})
	}

	if !containsString(allowedGroups, groupID) {
		reason := fmt.Sprintf("SSH-Gruppe %q ist für %s nicht freigegeben", groupID, agentName)
		publishAudit("[SSH Audit · BLOCKED] "+reason, map[string]any{
			"tool":    "ssh-exec",
			"blocked": true,
			"reason":  reason,
			"groupId": groupID,
			"layerId": layerID,
			"command": cmd,
		})
		writeErr(w, http.StatusForbidden, reason)
		return
	}

	// Enforce workspace command policy
	pol, err := s.deps.Store.GetPolicy(ws.ID)
	if err != nil {
		pol = config.DefaultPolicy()
	}
	if err := config.CheckCommandAllowed(pol, cmd); err != nil {
		publishAudit("[SSH Audit · POLICY BLOCKED] "+err.Error(), map[string]any{
			"tool":    "ssh-exec",
			"blocked": true,
			"reason":  err.Error(),
			"groupId": groupID,
			"layerId": layerID,
			"command": cmd,
		})
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}

	grp, ok := s.deps.SSH.GetGroup(groupID)
	if !ok {
		writeErr(w, http.StatusNotFound, "ssh group not found")
		return
	}

	// Enforce SSH group policy before dispatching
	if err := sshclient.CheckGroupCommandAllowed(grp, cmd); err != nil {
		publishAudit("[SSH Audit · GROUP POLICY BLOCKED] "+err.Error(), map[string]any{
			"tool":       "ssh-exec",
			"blocked":    true,
			"reason":     err.Error(),
			"groupId":    grp.ID,
			"groupName":  grp.Name,
			"accessMode": grp.AccessMode,
			"layerId":    layerID,
			"command":    cmd,
		})
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	results, err := s.deps.SSH.ExecOnGroup(ctx, groupID, hostID, cmd)
	if err != nil {
		publishAudit(fmt.Sprintf("[SSH Audit · ERROR] Gruppe %s: %v", grp.Name, err), map[string]any{
			"tool":      "ssh-exec",
			"groupId":   grp.ID,
			"groupName": grp.Name,
			"layerId":   layerID,
			"hostId":    hostID,
			"command":   cmd,
			"error":     err.Error(),
		})
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	okCount := 0
	for _, res := range results {
		if res.OK {
			okCount++
		}
	}
	publishAudit(
		fmt.Sprintf("[SSH Audit] Gruppe %s (%s): `%s` -> %d/%d Hosts OK", grp.Name, grp.AccessMode, cmd, okCount, len(results)),
		map[string]any{
			"tool":       "ssh-exec",
			"groupId":    grp.ID,
			"groupName":  grp.Name,
			"accessMode": grp.AccessMode,
			"layerId":    layerID,
			"hostId":     hostID,
			"command":    cmd,
			"okCount":    okCount,
			"totalHosts": len(results),
		},
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"workspaceId": ws.ID,
		"layerId":     layerID,
		"groupId":     grp.ID,
		"groupName":   grp.Name,
		"accessMode":  grp.AccessMode,
		"command":     cmd,
		"results":     results,
	})
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
