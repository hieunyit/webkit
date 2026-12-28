package backend

// SDK checklist of the DX fixture (docs/en/guides/plugin-dx-verification.md): one small function per v2 SDK surface a new
// plugin author reaches for, written the way the guides tell them to. They are plain functions of module.Deps so a
// unit test can hand them the fakes of go/module/moduletest.

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/hieunyit/webkit/go/module"
)

// IntegrationID is the operator-configured profile named in plugin.yaml capabilities.integrations.
const IntegrationID = "dx_echo"

// StatusDataset is the core dataset the reporting.iam bundle grants (datasets_read).
const StatusDataset = "core.users_by_status"

// FindPeople returns the names matching query, one page after the other (limit+1 keyset paging: Next is set only when
// a further row exists, so the loop never fetches an empty page). The capability is checked once up front so a
// withdrawn approval is one clear error and not the first of many failing calls.
func FindPeople(ctx context.Context, d module.Deps, query string, pageSize int) ([]string, int, error) {
	if err := d.Capabilities.Require(module.CapUsersDirectory); err != nil {
		return nil, 0, err
	}
	var names []string
	pages := 0
	var after module.Cursor
	for {
		pg, err := d.Directory.Users.Search(ctx, query, module.PageRequest{After: after, Limit: pageSize})
		if err != nil {
			return nil, pages, err
		}
		pages++
		for _, u := range pg.Items {
			names = append(names, u.Name)
		}
		if !pg.HasMore() {
			return names, pages, nil
		}
		after = pg.Next
	}
}

// NotifyAllowed reports whether the plugin may send notifications right now (a soft check: Has, not Require).
func NotifyAllowed(d module.Deps) bool { return d.Capabilities.Has("notify") }

// UsersByStatus runs the core dataset for the actor in ctx. The core checks datasets_read, then the actor's own
// permission, then the scope, so the plugin never sees more than the person asking.
func UsersByStatus(ctx context.Context, d module.Deps) (map[string]int64, error) {
	res, err := d.Datasets.Query(ctx, StatusDataset, module.DatasetQuery{Metrics: []string{"count"}, GroupBy: []string{"status"}})
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, row := range res.Rows {
		out[fmt.Sprint(row[0])] = row[1].(int64)
	}
	return out, nil
}

// FetchEcho calls the dx_echo integration. The base URL is the operator's host for the profile (Config key
// dx_echo_url); the transport adds credentials and refuses anything outside the approved policy.
func FetchEcho(ctx context.Context, d module.Deps, path string) (string, error) {
	cl, err := d.Integrations.Client(IntegrationID)
	if err != nil {
		return "", err // module.ErrIntegrationNotDeclared
	}
	base := d.Config.String("dx_echo_url", "")
	if base == "" {
		return "", errors.New("dx_echo_url is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+url.PathEscape(path), nil)
	if err != nil {
		return "", err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return "", err // wraps module.ErrIntegrationUnavailable until an admin approves the policy
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("dx_echo: status %d", resp.StatusCode)
	}
	return string(b), nil
}

// ExportCSV writes rows to the plugin Workspace (quota, TTL and cleanup are the core's) instead of os.MkdirTemp.
// On any error the partial file is removed, so a quota failure leaves nothing behind.
func ExportCSV(d module.Deps, name string, rows [][]string) (err error) {
	f, err := d.Workspace.Create(name)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = d.Workspace.Remove(name)
		}
	}()
	w := csv.NewWriter(f)
	if err = w.WriteAll(rows); err != nil { // WriteAll flushes
		return err
	}
	return w.Error()
}
