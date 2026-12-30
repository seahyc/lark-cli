package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/yjwong/lark-cli/internal/auth"
)

// ListMessagesOptions contains optional parameters for ListMessages
type ListMessagesOptions struct {
	StartTime string // Unix timestamp in seconds
	EndTime   string // Unix timestamp in seconds
	SortType  string // ByCreateTimeAsc or ByCreateTimeDesc
	PageSize  int    // 1-50, default 20
	PageToken string // Pagination token
}

// ListMessageReactionsOptions contains optional parameters for ListMessageReactions
type ListMessageReactionsOptions struct {
	ReactionType string // Emoji type (e.g., SMILE)
	PageSize     int    // 1-50, default 20
	PageToken    string // Pagination token
	UserIDType   string // open_id, union_id, user_id
}

// ListMessagesAsUser retrieves chat history using user token
func (c *Client) ListMessagesAsUser(containerIDType, containerID string, opts *ListMessagesOptions) ([]Message, bool, string, error) {
	if containerIDType == "" {
		containerIDType = "chat"
	}

	reqSize := 0
	if opts != nil {
		reqSize = opts.PageSize
	}
	pageSize := ClampPageSize(reqSize, 20, 50)

	params := url.Values{}
	params.Set("container_id_type", containerIDType)
	params.Set("container_id", containerID)
	params.Set("page_size", fmt.Sprintf("%d", pageSize))

	if opts != nil {
		if opts.StartTime != "" {
			params.Set("start_time", opts.StartTime)
		}
		if opts.EndTime != "" {
			params.Set("end_time", opts.EndTime)
		}
		if opts.SortType != "" {
			params.Set("sort_type", opts.SortType)
		}
		if opts.PageToken != "" {
			params.Set("page_token", opts.PageToken)
		}
	}

	path := "/im/v1/messages?" + params.Encode()

	var resp MessageListResponse
	if err := c.Get(path, &resp); err != nil {
		return nil, false, "", err
	}

	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}

	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// ListMessages retrieves chat history from a chat or thread
// containerIDType: "chat" for groups/private chats, "thread" for thread messages
// containerID: chat_id or thread_id
func (c *Client) ListMessages(containerIDType, containerID string, opts *ListMessagesOptions) ([]Message, bool, string, error) {
	if containerIDType == "" {
		containerIDType = "chat"
	}

	reqSize := 0
	if opts != nil {
		reqSize = opts.PageSize
	}
	pageSize := ClampPageSize(reqSize, 20, 50)

	// Build query parameters
	params := url.Values{}
	params.Set("container_id_type", containerIDType)
	params.Set("container_id", containerID)
	params.Set("page_size", fmt.Sprintf("%d", pageSize))

	if opts != nil {
		if opts.StartTime != "" {
			params.Set("start_time", opts.StartTime)
		}
		if opts.EndTime != "" {
			params.Set("end_time", opts.EndTime)
		}
		if opts.SortType != "" {
			params.Set("sort_type", opts.SortType)
		}
		if opts.PageToken != "" {
			params.Set("page_token", opts.PageToken)
		}
	}

	path := "/im/v1/messages?" + params.Encode()

	var resp MessageListResponse
	if err := c.GetWithTenantToken(path, &resp); err != nil {
		return nil, false, "", err
	}

	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}

	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// ListMessageReactions retrieves reactions for a message
func (c *Client) ListMessageReactions(messageID string, opts *ListMessageReactionsOptions) ([]MessageReaction, bool, string, error) {
	return c.listMessageReactions(messageID, opts, false)
}

// ListMessageReactionsAsUser retrieves reactions using the caller's user token,
// so normal message reads keep working in chats the bot has not joined.
func (c *Client) ListMessageReactionsAsUser(messageID string, opts *ListMessageReactionsOptions) ([]MessageReaction, bool, string, error) {
	return c.listMessageReactions(messageID, opts, true)
}

func (c *Client) listMessageReactions(messageID string, opts *ListMessageReactionsOptions, asUser bool) ([]MessageReaction, bool, string, error) {
	reqSize := 0
	if opts != nil {
		reqSize = opts.PageSize
	}
	pageSize := ClampPageSize(reqSize, 20, 50)

	params := url.Values{}
	params.Set("page_size", fmt.Sprintf("%d", pageSize))
	if opts != nil {
		if opts.ReactionType != "" {
			params.Set("reaction_type", opts.ReactionType)
		}
		if opts.PageToken != "" {
			params.Set("page_token", opts.PageToken)
		}
		if opts.UserIDType != "" {
			params.Set("user_id_type", opts.UserIDType)
		}
	}

	path := fmt.Sprintf("/im/v1/messages/%s/reactions?%s", url.PathEscape(messageID), params.Encode())

	var resp MessageReactionListResponse
	var err error
	if asUser {
		err = c.Get(path, &resp)
	} else {
		err = c.GetWithTenantToken(path, &resp)
	}
	if err != nil {
		return nil, false, "", err
	}

	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}

	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// GetMessageResource downloads a resource file (image, video, audio, file) from a message.
// resourceType must be "image" or "file" (file covers files, audio, and video).
// When asUser is true the user access token is used (required for P2P chats the bot isn't in);
// otherwise the tenant access token is used.
// Returns the response body (caller must close), content-type, and any error.
func (c *Client) GetMessageResource(messageID, fileKey, resourceType string, asUser bool) (io.ReadCloser, string, error) {
	if resourceType != "image" && resourceType != "file" {
		return nil, "", fmt.Errorf("invalid resource type: %s (must be 'image' or 'file')", resourceType)
	}

	path := fmt.Sprintf("/im/v1/messages/%s/resources/%s?type=%s", url.PathEscape(messageID), url.PathEscape(fileKey), resourceType)
	if asUser {
		return c.Download(path)
	}
	return c.DownloadWithTenantToken(path)
}

// uploadImageWithToken is the shared implementation for image uploads
func (c *Client) uploadImageWithToken(filePath string, token string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("failed to open image: %w", err)
	}
	defer file.Close()
	return c.uploadImage(file, filepath.Base(filePath), "message", token)
}

func (c *Client) uploadImage(image io.Reader, name, imageType, token string) (string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if err := writer.WriteField("image_type", imageType); err != nil {
		return "", fmt.Errorf("failed to write image_type: %w", err)
	}

	part, err := writer.CreateFormFile("image", name)
	if err != nil {
		return "", fmt.Errorf("failed to create image form: %w", err)
	}
	if _, err := io.Copy(part, image); err != nil {
		return "", fmt.Errorf("failed to read image: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("failed to finalize upload: %w", err)
	}

	url := apiBase() + "/im/v1/images"
	req, err := http.NewRequest("POST", url, &buf)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var uploadResp UploadImageResponse
	if err := json.Unmarshal(respBody, &uploadResp); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}

	if err := uploadResp.Err(); err != nil {
		return "", err
	}

	if uploadResp.Data.ImageKey == "" {
		return "", fmt.Errorf("API error: missing image_key")
	}

	return uploadResp.Data.ImageKey, nil
}

// UploadAvatarImage uploads a PNG for use as a group picture, as the bot.
func (c *Client) UploadAvatarImage(png []byte) (string, error) {
	if err := auth.EnsureValidTenantToken(); err != nil {
		return "", err
	}
	return c.uploadImage(bytes.NewReader(png), "avatar.png", "avatar", auth.GetTenantTokenStore().GetAccessToken())
}

// UploadMessageImage uploads an image for message sending using bot token
func (c *Client) UploadMessageImage(filePath string) (string, error) {
	if err := auth.EnsureValidTenantToken(); err != nil {
		return "", err
	}
	return c.uploadImageWithToken(filePath, auth.GetTenantTokenStore().GetAccessToken())
}

// UploadMessageImageAsUser uploads an image using user token
func (c *Client) UploadMessageImageAsUser(filePath string) (string, error) {
	if err := auth.EnsureValidToken(); err != nil {
		return "", err
	}
	return c.uploadImageWithToken(filePath, auth.GetTokenStore().GetAccessToken())
}

// IM upload size limits, from the Lark Open Platform docs:
//   - POST /open-apis/im/v1/files: "文件大小不得超过30M，且不允许上传空文件"
//     (file must not exceed 30M; empty files are rejected). Exceeding it
//     returns error 234006 "The file size exceed the max value"; a 0-byte
//     upload returns 234010.
//   - POST /open-apis/im/v1/images: images are capped at 10M.
//
// The docs say "30M"/"10M" without defining M; we treat it as MiB. The CLI
// pre-checks against these so a large file fails before any upload.
const (
	MaxIMFileBytes  int64 = 30 << 20
	MaxIMImageBytes int64 = 10 << 20
)

// uploadFileWithToken is the shared implementation for file uploads
func (c *Client) uploadFileWithToken(filePath, fileType, token string, durationMs int) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if err := writer.WriteField("file_type", fileType); err != nil {
		return "", fmt.Errorf("failed to write file_type: %w", err)
	}
	if err := writer.WriteField("file_name", filepath.Base(filePath)); err != nil {
		return "", fmt.Errorf("failed to write file_name: %w", err)
	}
	// Lark reads media/audio duration from this upload field, not from the
	// message content — without it the client renders the video as 00:00.
	if durationMs > 0 {
		if err := writer.WriteField("duration", strconv.Itoa(durationMs)); err != nil {
			return "", fmt.Errorf("failed to write duration: %w", err)
		}
	}

	part, err := writer.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return "", fmt.Errorf("failed to create file form: %w", err)
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("failed to finalize upload: %w", err)
	}

	url := apiBase() + "/im/v1/files"
	req, err := http.NewRequest("POST", url, &buf)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	var uploadResp UploadFileResponse
	if err := json.Unmarshal(respBody, &uploadResp); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}

	if err := uploadResp.Err(); err != nil {
		return "", err
	}

	if uploadResp.Data.FileKey == "" {
		return "", fmt.Errorf("API error: missing file_key")
	}

	return uploadResp.Data.FileKey, nil
}

// UploadFile uploads a file for message sending using bot token.
// fileType must be one of: opus, mp4, pdf, doc, xls, ppt, stream
// durationMs is the media/audio duration in milliseconds (0 to omit).
func (c *Client) UploadFile(filePath, fileType string, durationMs int) (string, error) {
	if err := auth.EnsureValidTenantToken(); err != nil {
		return "", err
	}
	return c.uploadFileWithToken(filePath, fileType, auth.GetTenantTokenStore().GetAccessToken(), durationMs)
}

// UploadFileAsUser uploads a file using user token.
// durationMs is the media/audio duration in milliseconds (0 to omit).
func (c *Client) UploadFileAsUser(filePath, fileType string, durationMs int) (string, error) {
	if err := auth.EnsureValidToken(); err != nil {
		return "", err
	}
	return c.uploadFileWithToken(filePath, fileType, auth.GetTokenStore().GetAccessToken(), durationMs)
}

// SendMessage sends a message to a user or chat as the bot (tenant token)
// receiveIDType: "open_id", "user_id", "email", "chat_id"
// receiveID: the recipient identifier
// msgType: "text" or "post"
// content: JSON string of message content (format depends on msgType)
func (c *Client) SendMessage(receiveIDType, receiveID, msgType, content string) (*SendMessageResponse, error) {
	path := fmt.Sprintf("/im/v1/messages?receive_id_type=%s", receiveIDType)

	req := SendMessageRequest{
		ReceiveID: receiveID,
		MsgType:   msgType,
		Content:   content,
	}

	var resp SendMessageResponse
	if err := c.PostWithTenantToken(path, req, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return &resp, nil
}

// SendMessageAsUser sends a message to a user or chat as the authenticated user
func (c *Client) SendMessageAsUser(receiveIDType, receiveID, msgType, content string) (*SendMessageResponse, error) {
	path := fmt.Sprintf("/im/v1/messages?receive_id_type=%s", receiveIDType)

	req := SendMessageRequest{
		ReceiveID: receiveID,
		MsgType:   msgType,
		Content:   content,
	}

	var resp SendMessageResponse
	if err := c.Post(path, req, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return &resp, nil
}

// ReplyMessage replies to a message by message_id as the bot
// msgType: "text" or "post"
// content: JSON string of message content (format depends on msgType)
// rootID: optional root message ID for thread replies
// replyInThread: whether to reply in thread
func (c *Client) ReplyMessage(messageID, msgType, content, rootID string, replyInThread bool) (*SendMessageResponse, error) {
	path := fmt.Sprintf("/im/v1/messages/%s/reply", url.PathEscape(messageID))

	req := ReplyMessageRequest{
		MsgType:       msgType,
		Content:       content,
		RootID:        rootID,
		ReplyInThread: replyInThread,
	}

	var resp SendMessageResponse
	if err := c.PostWithTenantToken(path, req, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return &resp, nil
}

// ReplyMessageAsUser replies to a message as the authenticated user
func (c *Client) ReplyMessageAsUser(messageID, msgType, content, rootID string, replyInThread bool) (*SendMessageResponse, error) {
	path := fmt.Sprintf("/im/v1/messages/%s/reply", url.PathEscape(messageID))

	req := ReplyMessageRequest{
		MsgType:       msgType,
		Content:       content,
		RootID:        rootID,
		ReplyInThread: replyInThread,
	}

	var resp SendMessageResponse
	if err := c.Post(path, req, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return &resp, nil
}

// EditMessage edits a sent message as the bot
func (c *Client) EditMessage(messageID, msgType, content string) error {
	return c.editMessageWithToken(messageID, msgType, content, false)
}

// EditMessageAsUser edits a sent message as the authenticated user
func (c *Client) EditMessageAsUser(messageID, msgType, content string) error {
	return c.editMessageWithToken(messageID, msgType, content, true)
}

func (c *Client) editMessageWithToken(messageID, msgType, content string, asUser bool) error {
	path := fmt.Sprintf("/im/v1/messages/%s", url.PathEscape(messageID))
	req := EditMessageRequest{MsgType: msgType, Content: content}
	var resp BaseResponse
	var err error
	if asUser {
		err = c.Put(path, req, &resp)
	} else {
		err = c.PutWithTenantToken(path, req, &resp)
	}
	if err != nil {
		return err
	}
	return resp.Err()
}

// RecallMessage recalls a message as the bot
func (c *Client) RecallMessage(messageID string) error {
	return c.recallMessageWithToken(messageID, false)
}

// RecallMessageAsUser recalls a message as the authenticated user
func (c *Client) RecallMessageAsUser(messageID string) error {
	return c.recallMessageWithToken(messageID, true)
}

func (c *Client) recallMessageWithToken(messageID string, asUser bool) error {
	path := fmt.Sprintf("/im/v1/messages/%s", url.PathEscape(messageID))
	var resp BaseResponse
	var err error
	if asUser {
		err = c.Delete(path, &resp)
	} else {
		err = c.DeleteWithTenantToken(path, &resp)
	}
	if err != nil {
		return err
	}
	return resp.Err()
}

// DeleteMessageReaction removes a reaction from a message
func (c *Client) DeleteMessageReaction(messageID, reactionID string) (*MessageReaction, error) {
	path := fmt.Sprintf("/im/v1/messages/%s/reactions/%s", url.PathEscape(messageID), url.PathEscape(reactionID))

	var resp DeleteMessageReactionResponse
	if err := c.DeleteWithTenantToken(path, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// AddMessageReaction adds an emoji reaction to a message
// messageID: the ID of the message to react to
// emojiType: emoji type key (e.g., "SMILE")
func (c *Client) AddMessageReaction(messageID, emojiType string) (*MessageReaction, error) {
	path := fmt.Sprintf("/im/v1/messages/%s/reactions", url.PathEscape(messageID))
	req := AddMessageReactionRequest{
		ReactionType: ReactionType{
			EmojiType: emojiType,
		},
	}

	var resp AddMessageReactionResponse
	if err := c.PostWithTenantToken(path, req, &resp); err != nil {
		return nil, err
	}

	if err := resp.Err(); err != nil {
		return nil, err
	}

	return resp.Data, nil
}
