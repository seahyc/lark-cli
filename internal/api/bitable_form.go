package api

import (
	"fmt"
	"net/url"
)

// BitableView is a view of a Bitable table (grid, kanban, form, ...).
type BitableView struct {
	ViewID          string `json:"view_id"`
	ViewName        string `json:"view_name"`
	ViewType        string `json:"view_type"`
	ViewPublicLevel string `json:"view_public_level,omitempty"`
}

// BitableForm is the metadata of a form view.
type BitableForm struct {
	Name           string  `json:"name"`
	Description    *string `json:"description"`
	Shared         bool    `json:"shared"`
	SharedURL      string  `json:"shared_url,omitempty"`
	SharedLimit    string  `json:"shared_limit,omitempty"`
	SubmitLimitOne bool    `json:"submit_limit_once"`
}

// BitableFormField is a question of a form view. FieldID points at the table
// field the answer is stored in; Title is the question text shown in the form.
type BitableFormField struct {
	FieldID     string  `json:"field_id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Required    bool    `json:"required"`
	Visible     bool    `json:"visible"`
}

type bitableViewsResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool          `json:"has_more"`
		PageToken string        `json:"page_token,omitempty"`
		Items     []BitableView `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

type bitableFormResponse struct {
	BaseResponse
	Data struct {
		Form *BitableForm `json:"form"`
	} `json:"data,omitempty"`
}

type bitableFormFieldsResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool               `json:"has_more"`
		PageToken string             `json:"page_token,omitempty"`
		Items     []BitableFormField `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// ListBitableViews lists the views of a table.
func (c *Client) ListBitableViews(appToken, tableID string) ([]BitableView, error) {
	return PaginateWith(func(pageToken string) ([]BitableView, bool, string, error) {
		path := fmt.Sprintf("/bitable/v1/apps/%s/tables/%s/views?page_size=100",
			url.PathEscape(appToken), url.PathEscape(tableID))
		if pageToken != "" {
			path += "&page_token=" + url.QueryEscape(pageToken)
		}
		var resp bitableViewsResponse
		if err := c.Get(path, &resp); err != nil {
			return nil, false, "", err
		}
		if err := resp.Err(); err != nil {
			return nil, false, "", err
		}
		return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
	})
}

// GetBitableForm returns a form view's metadata.
func (c *Client) GetBitableForm(appToken, tableID, formID string) (*BitableForm, error) {
	path := fmt.Sprintf("/bitable/v1/apps/%s/tables/%s/forms/%s",
		url.PathEscape(appToken), url.PathEscape(tableID), url.PathEscape(formID))
	var resp bitableFormResponse
	if err := c.Get(path, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	if resp.Data.Form == nil {
		return nil, fmt.Errorf("form %s returned no metadata", formID)
	}
	return resp.Data.Form, nil
}

// ListBitableFormFields lists a form view's questions.
func (c *Client) ListBitableFormFields(appToken, tableID, formID string) ([]BitableFormField, error) {
	return PaginateWith(func(pageToken string) ([]BitableFormField, bool, string, error) {
		path := fmt.Sprintf("/bitable/v1/apps/%s/tables/%s/forms/%s/fields?page_size=100",
			url.PathEscape(appToken), url.PathEscape(tableID), url.PathEscape(formID))
		if pageToken != "" {
			path += "&page_token=" + url.QueryEscape(pageToken)
		}
		var resp bitableFormFieldsResponse
		if err := c.Get(path, &resp); err != nil {
			return nil, false, "", err
		}
		if err := resp.Err(); err != nil {
			return nil, false, "", err
		}
		return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
	})
}
