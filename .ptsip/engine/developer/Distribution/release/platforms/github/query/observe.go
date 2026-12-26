// Package query observes GitHub release and Actions facts for release consumers.
package query

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

const maxResponse = 4 << 20

var (
	repositoryPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	digestPattern  = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	revision       = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

type Client struct {
	client     http.Client
	repository string
	apiVersion string
}

func New(config github.QueryInput, transport http.RoundTripper) (*Client, error) {
	_, dateErr := time.Parse("2006-01-02", config.APIVersion)
	if config.BaseURL != "https://api.github.com" || dateErr != nil ||
		!repositoryPart.MatchString(config.Repository.Owner) || !repositoryPart.MatchString(config.Repository.Repo) {
		return nil, fmt.Errorf("invalid GitHub query coordinates")
	}
	return &Client{
		client:     http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: refuseRedirect},
		repository: config.BaseURL + "/repos/" + config.Repository.Owner + "/" + config.Repository.Repo,
		apiVersion: config.APIVersion,
	}, nil
}

type HTTPError struct {
	Status int
}

func (e HTTPError) Error() string { return fmt.Sprintf("GitHub query returned HTTP %d", e.Status) }

type Release struct {
	ID          int64      `json:"id"`
	Tag         string     `json:"tag_name"`
	Name        string     `json:"name"`
	Body        string     `json:"body"`
	Draft       *bool      `json:"draft"`
	Prerelease  *bool      `json:"prerelease"`
	PublishedAt *time.Time `json:"published_at"`
	ObservedAt  time.Time  `json:"observed_at"`
}

func (c *Client) ReleaseByTag(ctx context.Context, tag string) (Release, error) {
	var observed Release
	if !validTag(tag) {
		return observed, fmt.Errorf("invalid GitHub release tag")
	}
	if _, err := c.get(ctx, "/releases/tags/"+url.PathEscape(tag), &observed); err != nil {
		return Release{}, err
	}
	if observed.ID <= 0 || observed.Tag != tag || observed.Draft == nil || observed.Prerelease == nil {
		return Release{}, fmt.Errorf("GitHub response does not identify the requested release")
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}

// ReleaseByID reads the exact carrier during draft lifecycle before it is
// necessarily addressable by the published release-by-tag endpoint.
func (c *Client) ReleaseByID(ctx context.Context, id int64) (Release, error) {
	var observed Release
	if id <= 0 {
		return observed, fmt.Errorf("invalid GitHub release ID")
	}
	if _, err := c.get(ctx, fmt.Sprintf("/releases/%d", id), &observed); err != nil {
		return Release{}, err
	}
	if observed.ID != id || !validTag(observed.Tag) || observed.Draft == nil || observed.Prerelease == nil {
		return Release{}, fmt.Errorf("GitHub response does not identify requested release")
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}

// Releases reads one actual provider page, not a caller-created release list.
func (c *Client) Releases(ctx context.Context, page int) ([]Release, bool, error) {
	if page < 1 {
		return nil, false, fmt.Errorf("invalid GitHub release page")
	}
	var rows []Release
	header, err := c.get(ctx, fmt.Sprintf("/releases?per_page=100&page=%d", page), &rows)
	if err != nil {
		return nil, false, err
	}
	if rows == nil {
		return nil, false, fmt.Errorf("GitHub response does not provide a release list")
	}
	seen := map[int64]bool{}
	for _, row := range rows {
		if row.ID <= 0 || !validTag(row.Tag) || row.Draft == nil || seen[row.ID] {
			return nil, false, fmt.Errorf("invalid GitHub release listing")
		}
		seen[row.ID] = true
	}
	return rows, hasNextPage(header), nil
}

type GitObject struct {
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

func (o GitObject) valid() bool {
	if !revision.MatchString(o.SHA) {
		return false
	}
	switch o.Type {
	case "commit", "tag", "tree", "blob":
		return true
	default:
		return false
	}
}

type TagReference struct {
	Ref        string    `json:"ref"`
	Object     GitObject `json:"object"`
	ObservedAt time.Time `json:"observed_at"`
}

// TagReference reports the Git object type. An annotated tag SHA cannot be
// used as a source commit by the receiving responsibility.
func (c *Client) TagReference(ctx context.Context, tag string) (TagReference, error) {
	if !validTag(tag) {
		return TagReference{}, fmt.Errorf("invalid GitHub tag reference")
	}
	var observed TagReference
	if _, err := c.get(ctx, "/git/ref/tags/"+url.PathEscape(tag), &observed); err != nil {
		return TagReference{}, err
	}
	if observed.Ref != "refs/tags/"+tag || !observed.Object.valid() {
		return TagReference{}, fmt.Errorf("GitHub response does not identify the requested tag reference")
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}

type TagObject struct {
	SHA        string    `json:"sha"`
	Tag        string    `json:"tag"`
	Object     GitObject `json:"object"`
	ObservedAt time.Time `json:"observed_at"`
}

// AnnotatedTag reads the selected tag object and preserves the type of its
// target. A consumer can follow that target without mistaking a tag SHA for a
// published source revision.
func (c *Client) AnnotatedTag(ctx context.Context, sha string) (TagObject, error) {
	if !revision.MatchString(sha) {
		return TagObject{}, fmt.Errorf("invalid GitHub tag object SHA")
	}
	var observed TagObject
	if _, err := c.get(ctx, "/git/tags/"+sha, &observed); err != nil {
		return TagObject{}, err
	}
	if observed.SHA != sha || !validTag(observed.Tag) || !observed.Object.valid() {
		return TagObject{}, fmt.Errorf("GitHub response does not identify the requested tag object")
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}

func validTag(tag string) bool {
	return tag != "" && strings.TrimSpace(tag) == tag && !strings.ContainsAny(tag, "\x00\r\n\\") &&
		tag != "." && !strings.Contains(tag, "..")
}

type Asset struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	State  string  `json:"state"`
	Size   int64   `json:"size"`
	Digest *string `json:"digest"`
}

type AssetPage struct {
	ReleaseID  int64     `json:"release_id"`
	Assets     []Asset   `json:"assets"`
	Page       int       `json:"page"`
	HasNext    bool      `json:"has_next"`
	ObservedAt time.Time `json:"observed_at"`
}

// ReleaseAssets reads one page; the caller controls evidence selection.
func (c *Client) ReleaseAssets(ctx context.Context, releaseID int64, page int) (AssetPage, error) {
	if releaseID < 1 || page < 1 {
		return AssetPage{}, fmt.Errorf("invalid GitHub assets selection")
	}
	var assets []Asset
	header, err := c.get(ctx, fmt.Sprintf("/releases/%d/assets?per_page=100&page=%d", releaseID, page), &assets)
	if err != nil {
		return AssetPage{}, err
	}
	if assets == nil {
		return AssetPage{}, fmt.Errorf("GitHub response does not provide a release asset list")
	}
	seen := make(map[int64]bool, len(assets))
	for _, asset := range assets {
		if asset.ID <= 0 || asset.Name == "" || asset.State == "" || asset.Size < 0 || seen[asset.ID] {
			return AssetPage{}, fmt.Errorf("invalid GitHub release asset record")
		}
		if asset.Digest != nil && !digestPattern.MatchString(*asset.Digest) {
			return AssetPage{}, fmt.Errorf("invalid GitHub release asset digest for %q", asset.Name)
		}
		seen[asset.ID] = true
	}
	return AssetPage{ReleaseID: releaseID, Assets: assets, Page: page, HasNext: hasNextPage(header), ObservedAt: time.Now().UTC()}, nil
}

type WorkflowRun struct {
	Repository     RepositoryIdentity `json:"repository"`
	HeadRepository RepositoryIdentity `json:"head_repository"`
	Path           string             `json:"path"`
	Event          string             `json:"event"`
	ID             int64              `json:"id"`
	WorkflowID     int64              `json:"workflow_id"`
	Attempt        int                `json:"run_attempt"`
	HeadSHA        string             `json:"head_sha"`
	Status         string             `json:"status"`
	Conclusion     *string            `json:"conclusion"`
	ObservedAt     time.Time          `json:"observed_at"`
}

func (c *Client) WorkflowRun(ctx context.Context, runID int64) (WorkflowRun, error) {
	var observed WorkflowRun
	if runID <= 0 {
		return observed, fmt.Errorf("invalid GitHub Actions run ID")
	}
	if _, err := c.get(ctx, fmt.Sprintf("/actions/runs/%d", runID), &observed); err != nil {
		return WorkflowRun{}, err
	}
	if observed.ID != runID || observed.WorkflowID < 1 || observed.Attempt < 1 || !revision.MatchString(observed.HeadSHA) || observed.Status == "" {
		return WorkflowRun{}, fmt.Errorf("GitHub response does not identify the requested Actions run")
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}

type WorkflowJob struct {
	Attempt    int            `json:"run_attempt"`
	Steps      []WorkflowStep `json:"steps"`
	ID         int64          `json:"id"`
	RunID      int64          `json:"run_id"`
	HeadSHA    string         `json:"head_sha"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Conclusion *string        `json:"conclusion"`
}

type WorkflowStep struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Conclusion *string `json:"conclusion"`
}

type WorkflowJobPage struct {
	TotalCount *int          `json:"total_count"`
	RunID      int64         `json:"run_id"`
	Attempt    int           `json:"attempt"`
	Jobs       []WorkflowJob `json:"jobs"`
	Page       int           `json:"page"`
	HasNext    bool          `json:"has_next"`
	ObservedAt time.Time     `json:"observed_at"`
}

// WorkflowJobs reads jobs for a single run attempt. The consumer chooses the
// applicable jobs, source revision and sufficiency requirements.
func (c *Client) WorkflowJobs(ctx context.Context, runID int64, attempt, page int) (WorkflowJobPage, error) {
	if runID < 1 || attempt < 1 || page < 1 {
		return WorkflowJobPage{}, fmt.Errorf("invalid GitHub workflow job selection")
	}
	var observed struct {
		Jobs       []WorkflowJob `json:"jobs"`
		TotalCount *int          `json:"total_count"`
	}
	endpoint := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100&page=%d", runID, attempt, page)
	header, err := c.get(ctx, endpoint, &observed)
	if err != nil {
		return WorkflowJobPage{}, err
	}
	if observed.Jobs == nil {
		return WorkflowJobPage{}, fmt.Errorf("GitHub response does not provide a workflow job list")
	}
	seen := make(map[int64]bool, len(observed.Jobs))
	for _, job := range observed.Jobs {
		if job.ID < 1 || job.RunID != runID || !revision.MatchString(job.HeadSHA) || job.Name == "" || job.Status == "" || seen[job.ID] {
			return WorkflowJobPage{}, fmt.Errorf("invalid GitHub workflow job record")
		}
		seen[job.ID] = true
	}
	return WorkflowJobPage{TotalCount: observed.TotalCount, RunID: runID, Attempt: attempt, Jobs: observed.Jobs, Page: page, HasNext: hasNextPage(header), ObservedAt: time.Now().UTC()}, nil
}

func hasNextPage(headers http.Header) bool {
	for _, link := range headers.Values("Link") {
		if strings.Contains(link, `rel="next"`) {
			return true
		}
	}
	return false
}

func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) get(ctx context.Context, endpoint string, result any) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.repository+endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", c.apiVersion)
	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("GitHub query: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, HTTPError{Status: response.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("read GitHub response: %w", err)
	}
	if len(raw) > maxResponse {
		return nil, fmt.Errorf("GitHub response exceeds the supported size")
	}
	if _, err := jsondoc.Decode(raw); err != nil {
		return nil, fmt.Errorf("invalid or duplicate-key GitHub response: %w", err)
	}
	if err := json.Unmarshal(raw, result); err != nil {
		return nil, fmt.Errorf("invalid GitHub response: %w", err)
	}
	return response.Header, nil
}
