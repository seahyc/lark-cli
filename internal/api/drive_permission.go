package api

import (
	"fmt"
	"net/url"
)

// FilePermissionResult is the answer to "may the current user do <action> on this file?".
type FilePermissionResult struct {
	Allowed bool
	OwnerID string
}

type filePermissionResponse struct {
	BaseResponse
	Data struct {
		AuthResult bool   `json:"auth_result"`
		OwnerID    string `json:"owner_id"`
	} `json:"data"`
}

// CheckFilePermission asks Drive whether the user token may perform action
// (view, edit, share, comment, export, copy, print, manage_public) on a file.
// docType is the Drive type, for example "file" or "docx".
func (c *Client) CheckFilePermission(token, docType, action string) (*FilePermissionResult, error) {
	path := fmt.Sprintf("/drive/v1/permissions/%s/members/auth?type=%s&action=%s",
		url.PathEscape(token), url.QueryEscape(docType), url.QueryEscape(action))
	var resp filePermissionResponse
	if err := c.Get(path, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return &FilePermissionResult{Allowed: resp.Data.AuthResult, OwnerID: resp.Data.OwnerID}, nil
}

// DownloadDeniedReason turns the view and export permission answers for a file
// whose download returned HTTP 403 into an error code and a plain explanation.
// owner is a display name or open_id and may be empty.
func DownloadDeniedReason(canView, canExport bool, owner string) (code, message string) {
	who := "the file owner"
	if owner != "" {
		who = "the file owner (" + owner + ")"
	}
	switch {
	case canView && !canExport:
		return "DOWNLOAD_DISABLED", "you can view this file but " + who +
			" has turned off download, export, copy and print for people with view access. " +
			"Open it in Lark to read it, or ask " + who + " to allow downloads"
	case !canView:
		return "NO_ACCESS", "you do not have access to this file. Ask " + who + " to share it with you"
	default:
		return "API_ERROR", "Lark refused the download (HTTP 403) although you have view and export rights; " +
			"the app may lack the drive:drive or drive:file:download scope (run 'lark auth login' again)"
	}
}
