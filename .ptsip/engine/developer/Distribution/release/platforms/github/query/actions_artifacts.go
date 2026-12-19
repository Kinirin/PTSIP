package query

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type RepositoryIdentity struct {
	ID int64 `json:"id"`
	FullName string `json:"full_name"`
}

func (c *Client) RepositoryIdentity(ctx context.Context) (RepositoryIdentity, error) {
	var fact RepositoryIdentity
	if _, err := c.get(ctx, "", &fact); err != nil {
		return fact, err
	}
	if fact.ID <= 0 || !strings.EqualFold(c.repository, "https://api.github.com/repos/"+fact.FullName) {
		return RepositoryIdentity{}, fmt.Errorf("GitHub repository identity differs from configured query")
	}
	return fact, nil
}

type WorkflowIdentity struct {
	ID int64 `json:"id"`
	Path string `json:"path"`
}

// Workflow reads a named workflow definition's service identity, not its run result.
func (c *Client) Workflow(ctx context.Context, filename string) (WorkflowIdentity, error) {
	var fact WorkflowIdentity
	if !repositoryPart.MatchString(filename) || !strings.HasSuffix(filename, ".yml") {
		return fact, fmt.Errorf("invalid workflow filename")
	}
	if _, err := c.get(ctx, "/actions/workflows/"+filename, &fact); err != nil {
		return fact, err
	}
	if fact.ID <= 0 || fact.Path != ".github/workflows/"+filename {
		return WorkflowIdentity{}, fmt.Errorf("workflow identity differs")
	}
	return fact, nil
}

// ArtifactRun describes the run membership actually supplied by the REST API.
// It deliberately does not claim an attempt or producing job association.
type ArtifactRun struct {
	ID int64 `json:"id"`
	RepositoryID int64 `json:"repository_id"`
	HeadRepositoryID int64 `json:"head_repository_id"`
	HeadSHA string `json:"head_sha"`
}

type WorkflowArtifact struct {
	ID int64 `json:"id"`
	Name string `json:"name"`
	Size int64 `json:"size_in_bytes"`
	Expired *bool `json:"expired"`
	ExpiresAt time.Time `json:"expires_at"`
	Digest *string `json:"digest"`
	Run ArtifactRun `json:"workflow_run"`
}

type WorkflowArtifactPage struct {
	Artifacts []WorkflowArtifact
	TotalCount int
	HasNext bool
}

// WorkflowArtifacts retrieves the run-scoped inventory one page at a time.
func (c *Client) WorkflowArtifacts(ctx context.Context, runID int64, page int) (WorkflowArtifactPage, error) {
	if runID <= 0 || page <= 0 {
		return WorkflowArtifactPage{}, fmt.Errorf("invalid Actions artifact page selection")
	}
	var response struct {
		Artifacts []WorkflowArtifact `json:"artifacts"`
		TotalCount *int `json:"total_count"`
	}
	header, err := c.get(ctx, fmt.Sprintf("/actions/runs/%d/artifacts?per_page=100&page=%d", runID, page), &response)
	if err != nil {
		return WorkflowArtifactPage{}, err
	}
	if response.Artifacts == nil || response.TotalCount == nil || *response.TotalCount < len(response.Artifacts) || len(response.Artifacts) > 100 {
		return WorkflowArtifactPage{}, fmt.Errorf("invalid Actions artifact inventory")
	}
	seen := map[int64]bool{}
	for _, artifact := range response.Artifacts {
		if artifact.ID <= 0 || artifact.Name == "" || artifact.Size < 0 || seen[artifact.ID] ||
			artifact.Run.ID != runID || artifact.Run.RepositoryID <= 0 || artifact.Run.HeadRepositoryID <= 0 ||
			!revision.MatchString(artifact.Run.HeadSHA) || artifact.Expired == nil {
			return WorkflowArtifactPage{}, fmt.Errorf("invalid or duplicate Actions artifact identity")
		}
		if artifact.Digest != nil && !digestPattern.MatchString(*artifact.Digest) {
			return WorkflowArtifactPage{}, fmt.Errorf("malformed Actions artifact digest")
		}
		seen[artifact.ID] = true
	}
	return WorkflowArtifactPage{response.Artifacts, *response.TotalCount, hasNextPage(header)}, nil
}

const maxEvidenceArchive = 8 << 20

var artifactStorageHost = regexp.MustCompile(`^productionresultssa[0-9]+\.blob\.core\.windows\.net$`)

// DownloadWorkflowArtifact obtains the selected archive from the service.
// The storage transport is separate from the API transport: no API token,
// cookies or redirect headers are forwarded to the signed storage URL.
func (c *Client) DownloadWorkflowArtifact(ctx context.Context, artifact WorkflowArtifact, storageTransport http.RoundTripper) ([]byte, error) {
	if artifact.ID <= 0 || artifact.Expired == nil || *artifact.Expired || !artifact.ExpiresAt.After(time.Now()) ||
		artifact.Digest == nil || !digestPattern.MatchString(*artifact.Digest) ||
		artifact.Size <= 0 || artifact.Size > maxEvidenceArchive {
		return nil, fmt.Errorf("missing, expired or unbounded Actions evidence archive")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.repository+fmt.Sprintf("/actions/artifacts/%d/zip", artifact.ID), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", c.apiVersion)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Actions archive request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		return nil, HTTPError{Status: res.StatusCode}
	}
	location, err := url.Parse(res.Header.Get("Location"))
	if err != nil || location.Scheme != "https" || location.User != nil || location.Opaque != "" ||
		location.Fragment != "" || !artifactStorageHost.MatchString(location.Host) ||
		!strings.HasPrefix(location.Path, "/actions-results/") || location.RawQuery == "" {
		return nil, fmt.Errorf("unapproved Actions archive storage redirect")
	}
	download, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("invalid Actions archive storage request")
	}
	download.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Transport: storageTransport, Timeout: 30*time.Second, CheckRedirect: refuseRedirect}
	body, err := client.Do(download)
	if err != nil {
		return nil, fmt.Errorf("Actions archive storage request failed")
	}
	defer body.Body.Close()
	if body.StatusCode != http.StatusOK {
		return nil, HTTPError{Status: body.StatusCode}
	}
	if encoding := body.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return nil, fmt.Errorf("unexpected Actions archive encoding")
	}
	raw, err := io.ReadAll(io.LimitReader(body.Body, artifact.Size+1))
	if err != nil || int64(len(raw)) != artifact.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != *artifact.Digest {
		return nil, fmt.Errorf("Actions evidence archive size or digest differs")
	}
	return raw, nil
}
