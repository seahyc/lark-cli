package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Limits the comment endpoints enforce. Over either one they answer with an
// unhelpful "invalid or missing parameters" (1069302), so callers check first.
const (
	// MaxCommentRunes is the total text length over all elements.
	MaxCommentRunes = 10000
	// MaxCommentReplyElements is the element count of one reply.
	MaxCommentReplyElements = 100
)

// Comment element kinds, as the new_comments endpoint names them.
const (
	CommentText    = "text"
	CommentMention = "mention_user"
	CommentLink    = "link"
)

// CommentElement is one piece of a comment: text, a mentioned person's
// open_id, or a link's URL.
type CommentElement struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// commentTextEscaper undoes the HTML unescaping Lark applies to comment text,
// so "&lt;" and "<" both arrive as written.
var commentTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// newCommentBody builds the new_comments request. An empty blockID comments on
// the whole document.
func newCommentBody(elements []CommentElement, blockID string) map[string]any {
	out := make([]map[string]any, 0, len(elements))
	for _, e := range elements {
		value := e.Value
		if e.Type == CommentText {
			value = commentTextEscaper.Replace(value)
		}
		// Each element carries its value under a key named after its type.
		out = append(out, map[string]any{"type": e.Type, e.Type: value})
	}
	body := map[string]any{"file_type": "docx", "reply_elements": out}
	if blockID != "" {
		body["anchor"] = map[string]any{"block_id": blockID}
	}
	return body
}

// commentReplyBody builds the reply request, which names the same three
// element kinds differently from new_comments.
func commentReplyBody(elements []CommentElement) map[string]any {
	out := make([]map[string]any, 0, len(elements))
	for _, e := range elements {
		switch e.Type {
		case CommentMention:
			out = append(out, map[string]any{"type": "person", "person": map[string]any{"user_id": e.Value}})
		case CommentLink:
			out = append(out, map[string]any{"type": "docs_link", "docs_link": map[string]any{"url": e.Value}})
		default:
			out = append(out, map[string]any{"type": "text_run", "text_run": map[string]any{"text": commentTextEscaper.Replace(e.Value)}})
		}
	}
	return map[string]any{"content": map[string]any{"elements": out}}
}

type commentCreatedResponse struct {
	BaseResponse
	Data struct {
		CommentID string `json:"comment_id"`
		ReplyID   string `json:"reply_id"`
	} `json:"data"`
}

// AddDocumentComment comments on a docx document, anchored to blockID or, when
// that is empty, on the whole document.
func (c *Client) AddDocumentComment(asUser bool, documentID, blockID string, elements []CommentElement) (commentID, replyID string, err error) {
	path := fmt.Sprintf("/drive/v1/files/%s/new_comments", url.PathEscape(documentID))
	var resp commentCreatedResponse
	if err := c.requestAs(asUser, http.MethodPost, path, newCommentBody(elements, blockID), &resp); err != nil {
		return "", "", err
	}
	if err := resp.Err(); err != nil {
		return "", "", err
	}
	return resp.Data.CommentID, resp.Data.ReplyID, nil
}

// ReplyDocumentComment replies in an existing comment thread of a docx document.
func (c *Client) ReplyDocumentComment(asUser bool, documentID, commentID string, elements []CommentElement) (replyID string, err error) {
	path := fmt.Sprintf("/drive/v1/files/%s/comments/%s/replies?file_type=docx", url.PathEscape(documentID), url.PathEscape(commentID))
	var resp commentCreatedResponse
	if err := c.requestAs(asUser, http.MethodPost, path, commentReplyBody(elements), &resp); err != nil {
		return "", err
	}
	if err := resp.Err(); err != nil {
		return "", err
	}
	return resp.Data.ReplyID, nil
}

// GetBotName returns the app bot's display name.
func (c *Client) GetBotName() (string, error) {
	var resp struct {
		BaseResponse
		Bot struct {
			AppName string `json:"app_name"`
		} `json:"bot"`
	}
	if err := c.GetWithTenantToken("/bot/v3/info", &resp); err != nil {
		return "", err
	}
	return resp.Bot.AppName, resp.Err()
}

// requestAs sends a request as the user, or as the bot when asUser is false.
func (c *Client) requestAs(asUser bool, method, path string, body, result any) error {
	if asUser {
		return c.doRequest(method, path, body, result)
	}
	return c.doRequestWithTenantToken(method, path, body, result)
}
