package aur

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

type Package struct {
	Description  string
	Maintainer   string
	PackageBase  string
	URL          string
	LastModified int64
	OutOfDate    int64
	Name         string  `json:"Name"`
	Version      string  `json:"Version"`
	NumVotes     int     `json:"NumVotes"`
	Popularity   float64 `json:"Popularity"`
}

type response struct {
	Results []Package `json:"results"`
	Error   string    `json:"error"`
}

type Client struct {
	httpClient *http.Client
	baseURL    string
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 4 * time.Second},
		baseURL:    "https://aur.archlinux.org/rpc/v5",
	}
}

func CanSearch(query string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(query)) >= 2
}

func (c *Client) Search(ctx context.Context, query string) ([]Package, error) {
	query = strings.TrimSpace(query)
	if !CanSearch(query) {
		return nil, nil
	}
	reqURL := fmt.Sprintf("%s/search/%s", c.baseURL, url.PathEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("aur rpc error: status %d", resp.StatusCode)
	}

	var data response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return nil, err
	}
	if data.Error != "" {
		return nil, fmt.Errorf("aur rpc error: %s", data.Error)
	}
	return data.Results, nil
}
