package confluencesource

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to one Confluence instance (Cloud under /wiki, or Server/DC
// at the deployment root). Basic auth with email + API token; an anonymous
// client works for public instances.
type Client struct {
	BaseURL string
	Email   string
	Token   string
	HTTP    *http.Client
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := strings.TrimSuffix(c.BaseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if c.Email != "" || c.Token != "" {
		req.SetBasicAuth(c.Email, c.Token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("confluence GET %s: status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type contentListPage struct {
	Results []struct {
		ID string `json:"id"`
	} `json:"results"`
	Start int `json:"start"`
	Limit int `json:"limit"`
	Size  int `json:"size"`
}

// ListPageIDs returns every current page id in the space (for the deletion
// sweep). Cheap: no body expansion.
func (c *Client) ListPageIDs(ctx context.Context, spaceKey string) ([]string, error) {
	ids := make([]string, 0)
	start := 0
	for {
		var page contentListPage
		q := url.Values{
			"spaceKey": {spaceKey},
			"type":     {"page"},
			"status":   {"current"},
			"limit":    {"500"},
			"start":    {strconv.Itoa(start)},
		}
		if err := c.get(ctx, "/rest/api/content", q, &page); err != nil {
			return nil, err
		}
		for _, r := range page.Results {
			ids = append(ids, r.ID)
		}
		if page.Size < page.Limit || page.Size == 0 {
			return ids, nil
		}
		start += page.Limit
	}
}

// Page is one Confluence page with its storage-format body.
type Page struct {
	ID       string
	Title    string
	URL      string // absolute web UI link
	Version  int
	Modified time.Time
	Storage  string   // storage-format XHTML
	Labels   []string
}

type contentSearchPage struct {
	Results []struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Version struct {
			Number int    `json:"number"`
			When   string `json:"when"`
		} `json:"version"`
		Body struct {
			Storage struct {
				Value string `json:"value"`
			} `json:"storage"`
		} `json:"body"`
		Metadata struct {
			Labels struct {
				Results []struct {
					Name string `json:"name"`
				} `json:"results"`
			} `json:"labels"`
		} `json:"metadata"`
		Links struct {
			WebUI string `json:"webui"`
		} `json:"_links"`
	} `json:"results"`
	Start int `json:"start"`
	Limit int `json:"limit"`
	Size  int `json:"size"`
}

// ChangedPages returns pages in the space modified after since (zero time =
// every page, the first-sync path), oldest first, with storage bodies.
func (c *Client) ChangedPages(ctx context.Context, spaceKey string, since time.Time) ([]Page, error) {
	cql := fmt.Sprintf(`type=page and space="%s"`, spaceKey)
	if !since.IsZero() {
		cql += fmt.Sprintf(` and lastmodified > "%s"`, since.UTC().Format("2006/01/02 15:04"))
	}
	cql += " order by lastmodified asc"
	pages := make([]Page, 0)
	start := 0
	for {
		var res contentSearchPage
		q := url.Values{
			"cql":    {cql},
			"expand": {"body.storage,version,metadata.labels"},
			"limit":  {"100"},
			"start":  {strconv.Itoa(start)},
		}
		if err := c.get(ctx, "/rest/api/content/search", q, &res); err != nil {
			return nil, err
		}
		for _, r := range res.Results {
			p := Page{
				ID:      r.ID,
				Title:   r.Title,
				Version: r.Version.Number,
				Storage: r.Body.Storage.Value,
			}
			if r.Links.WebUI != "" {
				p.URL = strings.TrimSuffix(c.BaseURL, "/") + r.Links.WebUI
			}
			if t, err := time.Parse(time.RFC3339, r.Version.When); err == nil {
				p.Modified = t
			}
			for _, l := range r.Metadata.Labels.Results {
				p.Labels = append(p.Labels, l.Name)
			}
			pages = append(pages, p)
		}
		if res.Size < res.Limit || res.Size == 0 {
			return pages, nil
		}
		start += res.Limit
	}
}
