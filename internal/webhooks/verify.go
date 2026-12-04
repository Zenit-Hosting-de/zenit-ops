package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// VerifyGitHubSignature validates a GitHub X-Hub-Signature-256 header ("sha256=<hex>")
// against the raw request body using HMAC-SHA256 and constant-time hmac.Equal.
func VerifyGitHubSignature(secret string, body []byte, sigHeader string) bool {
	if secret == "" {
		return false
	}
	sigHeader = strings.TrimSpace(sigHeader)
	const prefix = "sha256="
	if len(sigHeader) <= len(prefix) || !strings.EqualFold(sigHeader[:len(prefix)], prefix) {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimSpace(sigHeader[len(prefix):]))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	expected := mac.Sum(nil)
	return hmac.Equal(expected, provided)
}

// VerifyGitLabToken validates a GitLab X-Gitlab-Token header against the configured secret
// using constant-time comparison.
func VerifyGitLabToken(secret string, tokenHeader string) bool {
	if secret == "" || tokenHeader == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(secret), []byte(tokenHeader)) == 1
}

// ParseEvent normalizes a raw GitHub or GitLab webhook payload into a ParsedEvent.
func ParseEvent(provider string, eventHeader string, body []byte) (ParsedEvent, error) {
	prov := strings.ToLower(strings.TrimSpace(provider))
	switch prov {
	case ProviderGitHub:
		return parseGitHubEvent(eventHeader, body)
	case ProviderGitLab:
		return parseGitLabEvent(eventHeader, body)
	default:
		return ParsedEvent{}, fmt.Errorf("webhooks: unsupported provider %q", provider)
	}
}

func parseGitHubEvent(eventHeader string, body []byte) (ParsedEvent, error) {
	var raw struct {
		Action     string `json:"action"`
		Ref        string `json:"ref"`
		Compare    string `json:"compare"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
		Issue struct {
			Number  int    `json:"number"`
			Title   string `json:"title"`
			Body    string `json:"body"`
			State   string `json:"state"`
			HTMLURL string `json:"html_url"`
			User    struct {
				Login string `json:"login"`
			} `json:"user"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"issue"`
		PullRequest struct {
			Number  int    `json:"number"`
			Title   string `json:"title"`
			Body    string `json:"body"`
			State   string `json:"state"`
			HTMLURL string `json:"html_url"`
			Head    struct {
				Ref string `json:"ref"`
			} `json:"head"`
			User struct {
				Login string `json:"login"`
			} `json:"user"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"pull_request"`
		WorkflowRun struct {
			Name       string `json:"name"`
			RunNumber  int    `json:"run_number"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HeadBranch string `json:"head_branch"`
			HTMLURL    string `json:"html_url"`
		} `json:"workflow_run"`
		CheckSuite struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HeadBranch string `json:"head_branch"`
			URL        string `json:"url"`
		} `json:"check_suite"`
		CheckRun struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
			CheckSuite struct {
				HeadBranch string `json:"head_branch"`
			} `json:"check_suite"`
		} `json:"check_run"`
		HeadCommit struct {
			Message string `json:"message"`
		} `json:"head_commit"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, fmt.Errorf("webhooks: decode github payload: %w", err)
	}

	hdr := strings.ToLower(strings.TrimSpace(eventHeader))
	ev := ParsedEvent{
		Provider:    ProviderGitHub,
		EventHeader: strings.TrimSpace(eventHeader),
		Kind:        KindOther,
		Action:      strings.ToLower(strings.TrimSpace(raw.Action)),
		Repo:        strings.TrimSpace(raw.Repository.FullName),
	}

	switch hdr {
	case "issues":
		ev.Kind = KindIssue
		ev.Title = strings.TrimSpace(raw.Issue.Title)
		ev.Description = strings.TrimSpace(raw.Issue.Body)
		ev.URL = strings.TrimSpace(raw.Issue.HTMLURL)
		ev.Number = raw.Issue.Number
		ev.Status = strings.ToLower(strings.TrimSpace(raw.Issue.State))
		ev.Author = strings.TrimSpace(raw.Issue.User.Login)
		for _, l := range raw.Issue.Labels {
			if name := strings.TrimSpace(l.Name); name != "" {
				ev.Labels = append(ev.Labels, name)
			}
		}
		if name := strings.TrimSpace(raw.Label.Name); name != "" && !containsFold(ev.Labels, name) {
			ev.Labels = append(ev.Labels, name)
		}

	case "pull_request":
		ev.Kind = KindPullRequest
		ev.Title = strings.TrimSpace(raw.PullRequest.Title)
		ev.Description = strings.TrimSpace(raw.PullRequest.Body)
		ev.URL = strings.TrimSpace(raw.PullRequest.HTMLURL)
		ev.Number = raw.PullRequest.Number
		ev.Branch = strings.TrimSpace(raw.PullRequest.Head.Ref)
		ev.Status = strings.ToLower(strings.TrimSpace(raw.PullRequest.State))
		ev.Author = strings.TrimSpace(raw.PullRequest.User.Login)
		for _, l := range raw.PullRequest.Labels {
			if name := strings.TrimSpace(l.Name); name != "" {
				ev.Labels = append(ev.Labels, name)
			}
		}

	case "workflow_run":
		ev.Kind = KindPipeline
		ev.Title = strings.TrimSpace(raw.WorkflowRun.Name)
		ev.URL = strings.TrimSpace(raw.WorkflowRun.HTMLURL)
		ev.Number = raw.WorkflowRun.RunNumber
		ev.Branch = strings.TrimSpace(raw.WorkflowRun.HeadBranch)
		ev.Status = normalizePipelineStatus(raw.WorkflowRun.Conclusion, raw.WorkflowRun.Status)

	case "check_suite":
		ev.Kind = KindPipeline
		ev.Title = "Check Suite"
		ev.URL = strings.TrimSpace(raw.CheckSuite.URL)
		ev.Branch = strings.TrimSpace(raw.CheckSuite.HeadBranch)
		ev.Status = normalizePipelineStatus(raw.CheckSuite.Conclusion, raw.CheckSuite.Status)

	case "check_run":
		ev.Kind = KindPipeline
		ev.Title = strings.TrimSpace(raw.CheckRun.Name)
		ev.URL = strings.TrimSpace(raw.CheckRun.HTMLURL)
		ev.Branch = strings.TrimSpace(raw.CheckRun.CheckSuite.HeadBranch)
		ev.Status = normalizePipelineStatus(raw.CheckRun.Conclusion, raw.CheckRun.Status)

	case "push":
		ev.Kind = KindPush
		ev.Branch = strings.TrimPrefix(strings.TrimSpace(raw.Ref), "refs/heads/")
		ev.URL = strings.TrimSpace(raw.Compare)
		ev.Title = firstLine(raw.HeadCommit.Message)

	default:
		ev.Kind = KindOther
		ev.Title = strings.TrimSpace(eventHeader)
	}

	return ev, nil
}

func parseGitLabEvent(eventHeader string, body []byte) (ParsedEvent, error) {
	var raw struct {
		ObjectKind string `json:"object_kind"`
		Ref        string `json:"ref"`
		User       struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"user"`
		Project struct {
			PathWithNamespace string `json:"path_with_namespace"`
			WebURL            string `json:"web_url"`
		} `json:"project"`
		ObjectAttributes struct {
			ID           int    `json:"id"`
			IID          int    `json:"iid"`
			Title        string `json:"title"`
			Description  string `json:"description"`
			Action       string `json:"action"`
			State        string `json:"state"`
			Status       string `json:"status"`
			URL          string `json:"url"`
			Ref          string `json:"ref"`
			SourceBranch string `json:"source_branch"`
		} `json:"object_attributes"`
		Labels []struct {
			Title string `json:"title"`
		} `json:"labels"`
		Commits []struct {
			Message string `json:"message"`
			URL     string `json:"url"`
		} `json:"commits"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, fmt.Errorf("webhooks: decode gitlab payload: %w", err)
	}

	hdr := strings.ToLower(strings.TrimSpace(eventHeader))
	objKind := strings.ToLower(strings.TrimSpace(raw.ObjectKind))

	ev := ParsedEvent{
		Provider:    ProviderGitLab,
		EventHeader: strings.TrimSpace(eventHeader),
		Kind:        KindOther,
		Repo:        strings.TrimSpace(raw.Project.PathWithNamespace),
		Author:      strings.TrimSpace(raw.User.Username),
	}
	if ev.Author == "" {
		ev.Author = strings.TrimSpace(raw.User.Name)
	}

	for _, l := range raw.Labels {
		if title := strings.TrimSpace(l.Title); title != "" {
			ev.Labels = append(ev.Labels, title)
		}
	}

	switch {
	case hdr == "issue hook" || objKind == "issue":
		ev.Kind = KindIssue
		ev.Action = normalizeGitLabAction(raw.ObjectAttributes.Action)
		ev.Title = strings.TrimSpace(raw.ObjectAttributes.Title)
		ev.Description = strings.TrimSpace(raw.ObjectAttributes.Description)
		ev.URL = strings.TrimSpace(raw.ObjectAttributes.URL)
		ev.Number = raw.ObjectAttributes.IID
		ev.Status = strings.ToLower(strings.TrimSpace(raw.ObjectAttributes.State))

	case hdr == "merge request hook" || objKind == "merge_request":
		ev.Kind = KindPullRequest
		ev.Action = normalizeGitLabAction(raw.ObjectAttributes.Action)
		ev.Title = strings.TrimSpace(raw.ObjectAttributes.Title)
		ev.Description = strings.TrimSpace(raw.ObjectAttributes.Description)
		ev.URL = strings.TrimSpace(raw.ObjectAttributes.URL)
		ev.Number = raw.ObjectAttributes.IID
		ev.Branch = strings.TrimSpace(raw.ObjectAttributes.SourceBranch)
		ev.Status = strings.ToLower(strings.TrimSpace(raw.ObjectAttributes.State))

	case hdr == "pipeline hook" || objKind == "pipeline":
		ev.Kind = KindPipeline
		ev.Number = raw.ObjectAttributes.ID
		ev.Branch = strings.TrimSpace(raw.ObjectAttributes.Ref)
		ev.Status = normalizePipelineStatus(raw.ObjectAttributes.Status, "")
		ev.URL = strings.TrimSpace(raw.ObjectAttributes.URL)
		if ev.URL == "" && raw.Project.WebURL != "" && ev.Number > 0 {
			ev.URL = fmt.Sprintf("%s/-/pipelines/%d", strings.TrimRight(raw.Project.WebURL, "/"), ev.Number)
		}
		if ev.Branch != "" {
			ev.Title = fmt.Sprintf("Pipeline #%d (%s)", ev.Number, ev.Branch)
		} else {
			ev.Title = fmt.Sprintf("Pipeline #%d", ev.Number)
		}

	case hdr == "push hook" || objKind == "push":
		ev.Kind = KindPush
		ev.Branch = strings.TrimPrefix(strings.TrimSpace(raw.Ref), "refs/heads/")
		if len(raw.Commits) > 0 {
			ev.Title = firstLine(raw.Commits[len(raw.Commits)-1].Message)
			ev.URL = strings.TrimSpace(raw.Commits[len(raw.Commits)-1].URL)
		}

	default:
		ev.Kind = KindOther
		ev.Title = strings.TrimSpace(eventHeader)
		if ev.Title == "" {
			ev.Title = objKind
		}
	}

	return ev, nil
}

func normalizeGitLabAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "open":
		return "opened"
	case "reopen":
		return "reopened"
	case "close":
		return "closed"
	case "merge":
		return "merged"
	case "update":
		return "updated"
	default:
		return strings.ToLower(strings.TrimSpace(action))
	}
}

func normalizePipelineStatus(primary, fallback string) string {
	val := strings.ToLower(strings.TrimSpace(primary))
	if val == "" {
		val = strings.ToLower(strings.TrimSpace(fallback))
	}
	switch val {
	case "failure":
		return "failed"
	case "cancelled":
		return "canceled"
	default:
		return val
	}
}

func containsFold(items []string, target string) bool {
	for _, it := range items {
		if strings.EqualFold(it, target) {
			return true
		}
	}
	return false
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}
