package sheets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	HTTP          *http.Client
	BaseURL       string
	SpreadsheetID string
	Tokens        TokenSource
}

type spreadsheet struct {
	Sheets []struct {
		Properties struct {
			SheetID int    `json:"sheetId"`
			Title   string `json:"title"`
		} `json:"properties"`
	} `json:"sheets"`
}

type valueRange struct {
	Range  string     `json:"range"`
	Values [][]string `json:"values"`
}

func NewClient(httpClient *http.Client, baseURL, spreadsheetID string, tokens TokenSource) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	if baseURL == "" {
		baseURL = "https://sheets.googleapis.com"
	}
	return &Client{HTTP: httpClient, BaseURL: strings.TrimRight(baseURL, "/"), SpreadsheetID: spreadsheetID, Tokens: tokens}
}

func (c *Client) EnsureSheet(title string) error {
	ss, err := c.getSpreadsheet()
	if err != nil {
		return err
	}
	for _, sh := range ss.Sheets {
		if sh.Properties.Title == title {
			return nil
		}
	}
	body := map[string]any{
		"requests": []map[string]any{
			{"addSheet": map[string]any{"properties": map[string]any{"title": title}}},
		},
	}
	return c.postJSON(fmt.Sprintf("/v4/spreadsheets/%s:batchUpdate", url.PathEscape(c.SpreadsheetID)), body, nil)
}

func (c *Client) ClearSheet(title string) error {
	if err := c.EnsureSheet(title); err != nil {
		return err
	}
	rangeName := quoteSheet(title)
	return c.postJSON(fmt.Sprintf("/v4/spreadsheets/%s/values/%s:clear", url.PathEscape(c.SpreadsheetID), url.PathEscape(rangeName)), map[string]any{}, nil)
}

func (c *Client) ReadValues(title string) ([][]string, error) {
	if err := c.EnsureSheet(title); err != nil {
		return nil, err
	}
	rangeName := quoteSheet(title)
	var vr valueRange
	path := fmt.Sprintf("/v4/spreadsheets/%s/values/%s", url.PathEscape(c.SpreadsheetID), url.PathEscape(rangeName))
	if err := c.getJSON(path, &vr); err != nil {
		return nil, err
	}
	return vr.Values, nil
}

func (c *Client) WriteValues(title, a1 string, values [][]string) error {
	if err := c.EnsureSheet(title); err != nil {
		return err
	}
	rangeName := quoteSheet(title) + "!" + a1
	body := valueRange{Range: rangeName, Values: values}
	path := fmt.Sprintf("/v4/spreadsheets/%s/values/%s?valueInputOption=RAW", url.PathEscape(c.SpreadsheetID), url.PathEscape(rangeName))
	return c.putJSON(path, body, nil)
}

func (c *Client) AppendValues(title string, values [][]string) error {
	if len(values) == 0 {
		return nil
	}
	if err := c.EnsureSheet(title); err != nil {
		return err
	}
	rangeName := quoteSheet(title)
	body := valueRange{Values: values}
	path := fmt.Sprintf("/v4/spreadsheets/%s/values/%s:append?valueInputOption=RAW&insertDataOption=INSERT_ROWS", url.PathEscape(c.SpreadsheetID), url.PathEscape(rangeName))
	return c.postJSON(path, body, nil)
}

func (c *Client) getSpreadsheet() (*spreadsheet, error) {
	var ss spreadsheet
	path := fmt.Sprintf("/v4/spreadsheets/%s?fields=sheets.properties", url.PathEscape(c.SpreadsheetID))
	if err := c.getJSON(path, &ss); err != nil {
		return nil, err
	}
	return &ss, nil
}

func (c *Client) getJSON(path string, dest any) error {
	return c.doJSON(http.MethodGet, path, nil, dest)
}

func (c *Client) putJSON(path string, body any, dest any) error {
	return c.doJSON(http.MethodPut, path, body, dest)
}

func (c *Client) postJSON(path string, body any, dest any) error {
	return c.doJSON(http.MethodPost, path, body, dest)
}

func (c *Client) doJSON(method, path string, body any, dest any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Tokens != nil {
		tok, err := c.Tokens.Token()
		if err != nil {
			return fmt.Errorf("google auth: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("sheets %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if dest == nil || len(respBody) == 0 {
		return nil
	}
	return json.Unmarshal(respBody, dest)
}

func quoteSheet(title string) string {
	return "'" + strings.ReplaceAll(title, "'", "''") + "'"
}
