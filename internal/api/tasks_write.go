package api

import (
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// CreateTask creates a new task
func (c *Client) CreateTask(req *CreateTaskRequest) (*Task, error) {
	path := "/task/v2/tasks"
	var resp CreateTaskResponse
	if err := c.Post(path, req, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data.Task, nil
}

// UpdateTask updates a task
func (c *Client) UpdateTask(taskGUID string, fields map[string]interface{}, updateFields []string) (*Task, error) {
	path := fmt.Sprintf("/task/v2/tasks/%s", taskGUID)
	req := &UpdateTaskRequest{
		Task:         fields,
		UpdateFields: updateFields,
	}
	var resp CreateTaskResponse
	if err := c.Patch(path, req, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data.Task, nil
}

// CompleteTask marks a task as completed via PATCH with completed_at timestamp.
// Lark refuses to complete a task twice, so a refusal for a task that is already
// completed is reported as alreadyCompleted rather than as an error.
func (c *Client) CompleteTask(taskGUID string) (alreadyCompleted bool, err error) {
	path := fmt.Sprintf("/task/v2/tasks/%s", taskGUID)
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	req := map[string]interface{}{
		"task":          map[string]interface{}{"completed_at": now},
		"update_fields": []string{"completed_at"},
	}
	var resp BaseResponse
	if err := c.Patch(path, req, &resp); err != nil {
		return false, err
	}
	err = resp.Err()
	if err == nil {
		return false, nil
	}
	if task, getErr := c.GetTask(taskGUID); getErr == nil && task != nil && task.CompletedAt != "" && task.CompletedAt != "0" {
		return true, nil
	}
	return false, err
}

// ReopenTask reopens a completed task by setting completed_at to "0"
func (c *Client) ReopenTask(taskGUID string) error {
	path := fmt.Sprintf("/task/v2/tasks/%s", taskGUID)
	req := map[string]interface{}{
		"task":          map[string]interface{}{"completed_at": "0"},
		"update_fields": []string{"completed_at"},
	}
	var resp BaseResponse
	if err := c.Patch(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}

// AddTaskMembers adds members (assignees/followers) to a task
func (c *Client) AddTaskMembers(taskGUID string, members []TaskMember) error {
	path := fmt.Sprintf("/task/v2/tasks/%s/add_members", taskGUID)
	req := &AddTaskMemberRequest{Members: members}
	var resp BaseResponse
	if err := c.Post(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}

// RemoveTaskMembers removes members from a task
func (c *Client) RemoveTaskMembers(taskGUID string, members []TaskMember) error {
	path := fmt.Sprintf("/task/v2/tasks/%s/remove_members", taskGUID)
	req := &AddTaskMemberRequest{Members: members}
	var resp BaseResponse
	if err := c.Post(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}

// CreateSubtask creates a subtask under a parent task
func (c *Client) CreateSubtask(parentGUID string, req *CreateSubtaskRequest) (*Task, error) {
	path := fmt.Sprintf("/task/v2/tasks/%s/subtasks", parentGUID)
	var resp CreateTaskResponse
	if err := c.Post(path, req, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data.Task, nil
}

// ListSubtasks lists subtasks of a parent task
func (c *Client) ListSubtasks(parentGUID string, pageSize int, pageToken string) ([]Task, bool, string, error) {
	params := url.Values{}
	if pageSize > 0 {
		params.Set("page_size", fmt.Sprintf("%d", pageSize))
	}
	if pageToken != "" {
		params.Set("page_token", pageToken)
	}
	path := fmt.Sprintf("/task/v2/tasks/%s/subtasks?%s", parentGUID, params.Encode())
	var resp SubtaskListResponse
	if err := c.Get(path, &resp); err != nil {
		return nil, false, "", err
	}
	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}
	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// AddTaskComment adds a comment to a task
func (c *Client) AddTaskComment(taskGUID, content string) error {
	path := "/task/v2/comments"
	req := &TaskCommentRequest{Content: content, ResourceType: "task", ResourceID: taskGUID}
	var resp BaseResponse
	if err := c.Post(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}

// AddTaskReminder sets a reminder on a task
func (c *Client) AddTaskReminder(taskGUID string, relativeMinutes int) error {
	path := fmt.Sprintf("/task/v2/tasks/%s/reminders", taskGUID)
	req := &TaskReminderRequest{RelativeFireMinute: relativeMinutes}
	var resp BaseResponse
	if err := c.Post(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}

// ListTasklists lists all tasklists
func (c *Client) ListTasklists(pageSize int, pageToken string) ([]Tasklist, bool, string, error) {
	params := url.Values{}
	if pageSize > 0 {
		params.Set("page_size", fmt.Sprintf("%d", pageSize))
	}
	if pageToken != "" {
		params.Set("page_token", pageToken)
	}
	path := "/task/v2/tasklists?" + params.Encode()
	var resp TasklistListResponse
	if err := c.Get(path, &resp); err != nil {
		return nil, false, "", err
	}
	if err := resp.Err(); err != nil {
		return nil, false, "", err
	}
	return resp.Data.Items, resp.Data.HasMore, resp.Data.PageToken, nil
}

// CreateTasklist creates a new tasklist
func (c *Client) CreateTasklist(name string) (*Tasklist, error) {
	path := "/task/v2/tasklists"
	req := &CreateTasklistRequest{Name: name}
	var resp CreateTasklistResponse
	if err := c.Post(path, req, &resp); err != nil {
		return nil, err
	}
	if err := resp.Err(); err != nil {
		return nil, err
	}
	return resp.Data.Tasklist, nil
}

// AddTaskToTasklist adds a task to a tasklist
func (c *Client) AddTaskToTasklist(tasklistGUID, taskGUID string) error {
	path := fmt.Sprintf("/task/v2/tasks/%s/add_tasklist", taskGUID)
	req := map[string]string{"tasklist_guid": tasklistGUID}
	var resp BaseResponse
	if err := c.Post(path, req, &resp); err != nil {
		return err
	}
	return resp.Err()
}
