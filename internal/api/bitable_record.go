package api

import (
	"fmt"
	"net/url"
)

// SharedBitableRecord is a record with the link that opens it in Lark.
type SharedBitableRecord struct {
	RecordID  string         `json:"record_id"`
	Fields    map[string]any `json:"fields"`
	RecordURL string         `json:"record_url,omitempty"`
	SharedURL string         `json:"shared_url,omitempty"`
}

// GetRecord reads one record, with its links, as the user or as the bot.
func (c *Client) GetRecord(appToken, tableID, recordID string, asUser bool) (*SharedBitableRecord, error) {
	path := fmt.Sprintf("/bitable/v1/apps/%s/tables/%s/records/%s?with_shared_url=true",
		url.PathEscape(appToken), url.PathEscape(tableID), url.PathEscape(recordID))
	var resp struct {
		BaseResponse
		Data struct {
			Record SharedBitableRecord `json:"record"`
		} `json:"data"`
	}
	get := c.GetWithTenantToken
	if asUser {
		get = c.Get
	}
	if err := get(path, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return &resp.Data.Record, nil
}
