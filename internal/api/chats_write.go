package api

import (
	"fmt"
	"net/url"
	"strings"
)

// CreateChat creates a new group chat
func (c *Client) CreateChat(req *CreateChatRequest, asUser bool) (*CreateChatResponse, error) {
	return c.CreateChatWithKey(req, "", asUser)
}

// CreateChatWithKey is CreateChat with an idempotency key: Lark makes one group
// however often it is asked with the same one.
func (c *Client) CreateChatWithKey(req *CreateChatRequest, key string, asUser bool) (*CreateChatResponse, error) {
	path := "/im/v1/chats?set_bot_manager=false"
	if key != "" {
		path += "&uuid=" + url.QueryEscape(key)
	}
	var resp CreateChatResponse
	if asUser {
		if err := c.Post(path, req, &resp); err != nil {
			return nil, err
		}
	} else {
		if err := c.PostWithTenantToken(path, req, &resp); err != nil {
			return nil, err
		}
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetChat retrieves detailed chat information
func (c *Client) GetChat(chatID string, asUser bool) (*ChatDetail, error) {
	path := fmt.Sprintf("/im/v1/chats/%s", chatID)
	var resp GetChatResponse
	if asUser {
		if err := c.Get(path, &resp); err != nil {
			return nil, err
		}
	} else {
		if err := c.GetWithTenantToken(path, &resp); err != nil {
			return nil, err
		}
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// UpdateChat updates a chat's name or description
func (c *Client) UpdateChat(chatID string, req *UpdateChatRequest, asUser bool) error {
	path := fmt.Sprintf("/im/v1/chats/%s", chatID)
	var resp BaseResponse
	if asUser {
		if err := c.Put(path, req, &resp); err != nil {
			return err
		}
	} else {
		if err := c.PutWithTenantToken(path, req, &resp); err != nil {
			return err
		}
	}
	return resp.Err()
}

// ListChatMembers lists members of a chat
func (c *Client) ListChatMembers(chatID string, pageSize int, pageToken string, asUser bool) ([]ChatMember, bool, string, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	params := url.Values{}
	params.Set("page_size", fmt.Sprintf("%d", pageSize))
	if pageToken != "" {
		params.Set("page_token", pageToken)
	}
	path := fmt.Sprintf("/im/v1/chats/%s/members?%s", chatID, params.Encode())
	var resp ChatMembersResponse
	if asUser {
		if err := c.Get(path, &resp); err != nil {
			return nil, false, "", err
		}
	} else {
		if err := c.GetWithTenantToken(path, &resp); err != nil {
			return nil, false, "", err
		}
	}
	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}
	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// ChatMemberIDType returns the member_id_type the chat members API expects for id:
// "app_id" for a bot's app ID (cli_...), "open_id" for everything else.
func ChatMemberIDType(id string) string {
	if strings.HasPrefix(id, "cli_") {
		return "app_id"
	}
	return "open_id"
}

// groupChatMemberIDs splits ids by member_id_type, keeping the first-seen order of the types.
func groupChatMemberIDs(ids []string) ([]string, map[string][]string) {
	var order []string
	groups := map[string][]string{}
	for _, id := range ids {
		t := ChatMemberIDType(id)
		if _, ok := groups[t]; !ok {
			order = append(order, t)
		}
		groups[t] = append(groups[t], id)
	}
	return order, groups
}

// AddChatMembers adds members to a chat. memberIDs may mix user open_ids (ou_...) and bot
// app IDs (cli_...); each kind goes in its own request with the matching member_id_type.
func (c *Client) AddChatMembers(chatID string, memberIDs []string, asUser bool) error {
	order, groups := groupChatMemberIDs(memberIDs)
	for _, t := range order {
		path := fmt.Sprintf("/im/v1/chats/%s/members?member_id_type=%s", chatID, t)
		req := &ModifyChatMembersRequest{IDList: groups[t]}
		var resp BaseResponse
		var err error
		if asUser {
			err = c.Post(path, req, &resp)
		} else {
			err = c.PostWithTenantToken(path, req, &resp)
		}
		if err != nil {
			return err
		}
		if err := resp.Err(); err != nil {
			return err
		}
	}
	return nil
}

// RemoveChatMembers removes members from a chat. Like AddChatMembers, it accepts user
// open_ids and bot app IDs in one list.
func (c *Client) RemoveChatMembers(chatID string, memberIDs []string, asUser bool) error {
	order, groups := groupChatMemberIDs(memberIDs)
	for _, t := range order {
		path := fmt.Sprintf("/im/v1/chats/%s/members?member_id_type=%s", chatID, t)
		req := &ModifyChatMembersRequest{IDList: groups[t]}
		var resp BaseResponse
		var err error
		if asUser {
			err = c.DeleteWithBody(path, req, &resp)
		} else {
			// No tenant delete-with-body exists, use raw approach
			err = c.doRequestWithTenantToken("DELETE", path, req, &resp)
		}
		if err != nil {
			return err
		}
		if err := resp.Err(); err != nil {
			return err
		}
	}
	return nil
}

// PinMessage pins a message in a chat
func (c *Client) PinMessage(messageID string, asUser bool) (*PinnedMessage, error) {
	path := "/im/v1/pins"
	req := &PinMessageRequest{MessageID: messageID}
	var resp PinMessageResponse
	if asUser {
		if err := c.Post(path, req, &resp); err != nil {
			return nil, err
		}
	} else {
		if err := c.PostWithTenantToken(path, req, &resp); err != nil {
			return nil, err
		}
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	if resp.Data != nil {
		return resp.Data.Pin, nil
	}
	return nil, nil
}

// UnpinMessage unpins a message
func (c *Client) UnpinMessage(messageID string, asUser bool) error {
	path := fmt.Sprintf("/im/v1/pins/%s", messageID)
	var resp BaseResponse
	if asUser {
		if err := c.Delete(path, &resp); err != nil {
			return err
		}
	} else {
		if err := c.DeleteWithTenantToken(path, &resp); err != nil {
			return err
		}
	}
	return resp.Err()
}

// ListPinnedMessages lists pinned messages in a chat
func (c *Client) ListPinnedMessages(chatID string, asUser bool) ([]PinnedMessage, error) {
	path := fmt.Sprintf("/im/v1/pins?chat_id=%s", chatID)
	var resp ListPinsResponse
	if asUser {
		if err := c.Get(path, &resp); err != nil {
			return nil, err
		}
	} else {
		if err := c.GetWithTenantToken(path, &resp); err != nil {
			return nil, err
		}
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data.Items, nil
}

// DeleteChat disbands a group chat (requires owner or admin privileges)
func (c *Client) DeleteChat(chatID string, asUser bool) error {
	path := fmt.Sprintf("/im/v1/chats/%s", chatID)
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

// GetChatLink gets a shareable link for a chat
func (c *Client) GetChatLink(chatID string, asUser bool) (string, error) {
	path := fmt.Sprintf("/im/v1/chats/%s/link", chatID)
	var resp ChatLinkResponse
	if asUser {
		if err := c.Post(path, nil, &resp); err != nil {
			return "", err
		}
	} else {
		if err := c.PostWithTenantToken(path, nil, &resp); err != nil {
			return "", err
		}
	}
	if err := resp.Err(); err != nil {
		return "", err
	}
	return resp.Data.ShareLink, nil
}
