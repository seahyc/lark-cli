package api

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// TimeInfo represents Lark's time structure
type TimeInfo struct {
	Date      string `json:"date,omitempty"`      // For all-day events: "2026-01-02"
	Timestamp string `json:"timestamp,omitempty"` // Unix seconds as string
	Timezone  string `json:"timezone,omitempty"`  // IANA timezone
}

// Location represents an event location
type Location struct {
	Name      string  `json:"name,omitempty"`
	Address   string  `json:"address,omitempty"`
	Latitude  float64 `json:"latitude,omitempty"`
	Longitude float64 `json:"longitude,omitempty"`
}

// Vchat represents video conference info
type Vchat struct {
	VcType      string `json:"vc_type,omitempty"`
	MeetingURL  string `json:"meeting_url,omitempty"`
	IconType    string `json:"icon_type,omitempty"`
	Description string `json:"description,omitempty"`
}

// Reminder represents an event reminder
type Reminder struct {
	Minutes int `json:"minutes"`
}

// Attendee represents an event attendee
type Attendee struct {
	Type            string `json:"type,omitempty"` // user, chat, resource, third_party
	AttendeeID      string `json:"attendee_id,omitempty"`
	UserID          string `json:"user_id,omitempty"`
	DisplayName     string `json:"display_name,omitempty"`
	RsvpStatus      string `json:"rsvp_status,omitempty"` // needs_action, accept, tentative, decline
	IsOptional      bool   `json:"is_optional,omitempty"`
	IsOrganizer     bool   `json:"is_organizer,omitempty"`
	IsExternal      bool   `json:"is_external,omitempty"`
	ThirdPartyEmail string `json:"third_party_email,omitempty"`
}

// Event represents a calendar event from Lark API
type Event struct {
	EventID             string     `json:"event_id,omitempty"`
	OrganizerCalendarID string     `json:"organizer_calendar_id,omitempty"`
	Summary             string     `json:"summary,omitempty"`
	Description         string     `json:"description,omitempty"`
	StartTime           *TimeInfo  `json:"start_time,omitempty"`
	EndTime             *TimeInfo  `json:"end_time,omitempty"`
	Vchat               *Vchat     `json:"vchat,omitempty"`
	Visibility          string     `json:"visibility,omitempty"`
	AttendeeAbility     string     `json:"attendee_ability,omitempty"`
	FreeBusyStatus      string     `json:"free_busy_status,omitempty"`
	Location            *Location  `json:"location,omitempty"`
	Color               int        `json:"color,omitempty"`
	Reminders           []Reminder `json:"reminders,omitempty"`
	Recurrence          string     `json:"recurrence,omitempty"`
	Status              string     `json:"status,omitempty"` // tentative, confirmed, cancelled
	IsException         bool       `json:"is_exception,omitempty"`
	RecurringEventID    string     `json:"recurring_event_id,omitempty"`
	CreateTime          string     `json:"create_time,omitempty"`
	Attendees           []Attendee `json:"attendees,omitempty"`
	HasMoreAttendee     bool       `json:"has_more_attendee,omitempty"`
}

// Calendar represents a Lark calendar
type Calendar struct {
	CalendarID  string `json:"calendar_id"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"` // primary, shared, google, exchange, resource
	Color       int    `json:"color,omitempty"`
	Role        string `json:"role,omitempty"` // owner, writer, reader, free_busy_reader
}

// --- API Response Types ---

// BaseResponse is the common response structure
type BaseResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// Err returns an error if the API response indicates failure, nil otherwise.
func (r BaseResponse) Err() error {
	if r.Code != 0 {
		return fmt.Errorf("API error (code %d): %s", r.Code, r.Msg)
	}
	return nil
}

// UserCalendar wraps calendar with user info (for primary calendar response)
type UserCalendar struct {
	Calendar *Calendar `json:"calendar,omitempty"`
	UserID   string    `json:"user_id,omitempty"`
}

// CalendarResponse is the response from calendar endpoints
type CalendarResponse struct {
	BaseResponse
	Data struct {
		Calendar  *Calendar      `json:"calendar,omitempty"`  // For single calendar get
		Calendars []UserCalendar `json:"calendars,omitempty"` // For primary calendar
	} `json:"data,omitempty"`
}

// CalendarListResponse is the response from list calendars
type CalendarListResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool       `json:"has_more"`
		PageToken string     `json:"page_token,omitempty"`
		Calendars []Calendar `json:"calendars,omitempty"`
	} `json:"data,omitempty"`
}

// EventResponse is the response from single event endpoints
type EventResponse struct {
	BaseResponse
	Data struct {
		Event *Event `json:"event,omitempty"`
	} `json:"data,omitempty"`
}

// EventListResponse is the response from list events
type EventListResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool    `json:"has_more"`
		PageToken string  `json:"page_token,omitempty"`
		SyncToken string  `json:"sync_token,omitempty"`
		Items     []Event `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// EventOrganizer represents the organizer info from instance_view API
type EventOrganizer struct {
	UserID      string `json:"user_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// InstanceViewItem represents an event instance from the instance_view API
// This has a slightly different structure from EventInstance
type InstanceViewItem struct {
	EventID             string          `json:"event_id"`
	Summary             string          `json:"summary,omitempty"`
	Description         string          `json:"description,omitempty"`
	StartTime           *TimeInfo       `json:"start_time,omitempty"`
	EndTime             *TimeInfo       `json:"end_time,omitempty"`
	Status              string          `json:"status,omitempty"`
	IsException         bool            `json:"is_exception,omitempty"`
	AppLink             string          `json:"app_link,omitempty"`
	OrganizerCalendarID string          `json:"organizer_calendar_id,omitempty"`
	Vchat               *Vchat          `json:"vchat,omitempty"`
	Visibility          string          `json:"visibility,omitempty"`
	AttendeeAbility     string          `json:"attendee_ability,omitempty"`
	FreeBusyStatus      string          `json:"free_busy_status,omitempty"`
	Location            *Location       `json:"location,omitempty"`
	Color               int             `json:"color,omitempty"`
	RecurringEventID    string          `json:"recurring_event_id,omitempty"`
	EventOrganizer      *EventOrganizer `json:"event_organizer,omitempty"`
	Attendees           []Attendee      `json:"attendees,omitempty"`
}

// InstanceViewResponse is the response from the instance_view API
type InstanceViewResponse struct {
	BaseResponse
	Data struct {
		Items []InstanceViewItem `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// AttendeeListResponse is the response from list event attendees
type AttendeeListResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool       `json:"has_more"`
		PageToken string     `json:"page_token,omitempty"`
		Items     []Attendee `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// CreateAttendeeResponse is the response from create event attendees
type CreateAttendeeResponse struct {
	BaseResponse
	Data struct {
		Attendees []Attendee `json:"attendees,omitempty"`
	} `json:"data,omitempty"`
}

// ChatMemberAttendee represents a member of a chat group invitee
type ChatMemberAttendee struct {
	RsvpStatus  string `json:"rsvp_status,omitempty"`
	IsOptional  bool   `json:"is_optional,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	OpenID      string `json:"open_id,omitempty"`
	IsOrganizer bool   `json:"is_organizer,omitempty"`
	IsExternal  bool   `json:"is_external,omitempty"`
}

// ChatMemberAttendeesResponse is the response from list chat member attendees
type ChatMemberAttendeesResponse struct {
	BaseResponse
	Data struct {
		Items     []ChatMemberAttendee `json:"items,omitempty"`
		HasMore   bool                 `json:"has_more"`
		PageToken string               `json:"page_token,omitempty"`
	} `json:"data,omitempty"`
}

// --- CLI Output Types (JSON for Claude Code) ---

// OutputAttendee is the simplified attendee format for CLI output
type OutputAttendee struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`        // user, chat, resource, third_party
	RsvpStatus  string `json:"rsvp_status,omitempty"` // needs_action, accept, tentative, decline
	IsOrganizer bool   `json:"is_organizer,omitempty"`
	IsOptional  bool   `json:"is_optional,omitempty"`
	Email       string `json:"email,omitempty"` // for third_party type
}

// OutputEvent is the simplified event format for CLI output
type OutputEvent struct {
	ID            string           `json:"id"`
	Summary       string           `json:"summary"`
	Description   string           `json:"description,omitempty"`
	Start         string           `json:"start"` // ISO 8601 with timezone
	End           string           `json:"end"`   // ISO 8601 with timezone
	AllDay        bool             `json:"all_day,omitempty"`
	Location      string           `json:"location,omitempty"`
	Color         string           `json:"color,omitempty"`      // Hex color like "#579FFF", empty if using calendar color
	Visibility    string           `json:"visibility,omitempty"` // default, public, private
	Organizer     string           `json:"organizer,omitempty"`
	Attendees     []OutputAttendee `json:"attendees,omitempty"`
	MeetingURL    string           `json:"meeting_url,omitempty"`
	Recurrence    string           `json:"recurrence,omitempty"`
	ConflictsWith []string         `json:"conflicts_with,omitempty"`
	RsvpStatus    string           `json:"rsvp_status,omitempty"` // User's RSVP status: needs_action, accept, tentative, decline
}

// Conflict represents a detected scheduling conflict
type Conflict struct {
	Type                  string   `json:"type"`                              // "overlap" or "insufficient_buffer"
	EventIDs              []string `json:"events"`                            // IDs of conflicting events
	OverlapMinutes        int      `json:"overlap_minutes,omitempty"`         // Duration of overlap
	GapMinutes            int      `json:"gap_minutes,omitempty"`             // Gap between events (for buffer)
	RequiredBufferMinutes int      `json:"required_buffer_minutes,omitempty"` // Required buffer
}

// OutputEventList is the list events response for CLI
type OutputEventList struct {
	Events       []OutputEvent `json:"events"`
	Count        int           `json:"count"`
	Conflicts    []Conflict    `json:"conflicts,omitempty"`
	HasConflicts bool          `json:"has_conflicts,omitempty"`
}

// OutputError is the error response format for CLI
type OutputError struct {
	Error   bool   `json:"error"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// OutputAuthStatus is the auth status response for CLI
type OutputAuthStatus struct {
	Authenticated bool            `json:"authenticated"`
	User          string          `json:"user,omitempty"`
	ExpiresAt     time.Time       `json:"expires_at,omitempty"`
	RefreshAt     time.Time       `json:"refresh_token_expires_at,omitempty"`
	GrantedGroups []string        `json:"granted_groups,omitempty"`
	ScopeGroups   map[string]bool `json:"scope_groups,omitempty"`
}

// OutputSuccess is a generic success response
type OutputSuccess struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
}

// --- Freebusy Types ---

// FreebusyRequest is the request body for freebusy API
type FreebusyRequest struct {
	TimeMin                 string `json:"time_min"`
	TimeMax                 string `json:"time_max"`
	UserID                  string `json:"user_id,omitempty"`
	RoomID                  string `json:"room_id,omitempty"`
	IncludeExternalCalendar bool   `json:"include_external_calendar,omitempty"`
	OnlyBusy                bool   `json:"only_busy,omitempty"`
}

// FreebusyPeriod represents a busy time period
type FreebusyPeriod struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// FreebusyResponse is the response from freebusy API
type FreebusyResponse struct {
	BaseResponse
	Data struct {
		FreebusyList []FreebusyPeriod `json:"freebusy_list"`
	} `json:"data"`
}

// OutputFreebusy is the freebusy response for CLI
type OutputFreebusy struct {
	Query       OutputFreebusyQuery    `json:"query"`
	BusyPeriods []OutputFreebusyPeriod `json:"busy_periods"`
}

// OutputFreebusyQuery describes the query parameters
type OutputFreebusyQuery struct {
	From   string `json:"from"`
	To     string `json:"to"`
	UserID string `json:"user_id,omitempty"`
	RoomID string `json:"room_id,omitempty"`
}

// OutputFreebusyPeriod is a busy period for CLI output
type OutputFreebusyPeriod struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// --- User Lookup Types ---

// UserLookupRequest is the request body for user lookup API
type UserLookupRequest struct {
	Emails  []string `json:"emails,omitempty"`
	Mobiles []string `json:"mobiles,omitempty"`
}

// UserContactInfo represents a user's contact info from lookup
type UserContactInfo struct {
	UserID string `json:"user_id"`
	Email  string `json:"email,omitempty"`
	Mobile string `json:"mobile,omitempty"`
}

// UserLookupResponse is the response from user lookup API
type UserLookupResponse struct {
	BaseResponse
	Data struct {
		UserList []UserContactInfo `json:"user_list"`
	} `json:"data"`
}

// OutputUserLookup is the user lookup response for CLI
type OutputUserLookup struct {
	Users []OutputUserInfo `json:"users"`
}

// OutputUserInfo is a user info for CLI output
type OutputUserInfo struct {
	UserID string `json:"user_id"`
	Email  string `json:"email,omitempty"`
	Mobile string `json:"mobile,omitempty"`
}

// --- Common Free Time Types ---

// CommonFreeTimeRequest is the request body for common free time API
type CommonFreeTimeRequest struct {
	UserIDs                 []string `json:"user_ids"`
	StartTime               string   `json:"start_time"` // "YYYY-MM-DD HH:MM:SS"
	EndTime                 string   `json:"end_time"`   // "YYYY-MM-DD HH:MM:SS"
	Timezone                string   `json:"timezone"`
	OnlyBusy                bool     `json:"only_busy,omitempty"`
	IncludeExternalCalendar bool     `json:"include_external_calendar,omitempty"`
	EnableWorkHour          bool     `json:"enable_work_hour,omitempty"`
	MinTimeLength           int      `json:"min_time_length,omitempty"`
	Limit                   int      `json:"limit,omitempty"`
}

// FreeTimeSlot represents a free time slot from the API
type FreeTimeSlot struct {
	StartTime string `json:"start_time"` // "YYYY-MM-DD HH:MM:SS"
	EndTime   string `json:"end_time"`   // "YYYY-MM-DD HH:MM:SS"
	Length    int    `json:"length"`     // seconds
}

// CommonFreeTimeResponse is the response from common free time API
type CommonFreeTimeResponse struct {
	BaseResponse
	Data struct {
		Items []FreeTimeSlot `json:"items"`
	} `json:"data"`
}

// OutputCommonFreeTime is the common free time response for CLI
type OutputCommonFreeTime struct {
	Query     OutputCommonFreeTimeQuery `json:"query"`
	FreeSlots []OutputFreeTimeSlot      `json:"free_slots"`
}

// OutputCommonFreeTimeQuery describes the query parameters
type OutputCommonFreeTimeQuery struct {
	Users    []string `json:"users"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Timezone string   `json:"timezone"`
}

// OutputFreeTimeSlot is a free time slot for CLI output
type OutputFreeTimeSlot struct {
	Start         string `json:"start"`
	End           string `json:"end"`
	LengthMinutes int    `json:"length_minutes"`
}

// --- Contact Types ---

// ContactUserStatus represents a user's status
type ContactUserStatus struct {
	IsFrozen    bool `json:"is_frozen,omitempty"`
	IsResigned  bool `json:"is_resigned,omitempty"`
	IsActivated bool `json:"is_activated,omitempty"`
	IsExited    bool `json:"is_exited,omitempty"`
	IsUnjoin    bool `json:"is_unjoin,omitempty"`
}

// ContactUser represents a user from the Contacts API
type ContactUser struct {
	UnionID         string             `json:"union_id,omitempty"`
	UserID          string             `json:"user_id,omitempty"`
	OpenID          string             `json:"open_id,omitempty"`
	Name            string             `json:"name,omitempty"`
	EnName          string             `json:"en_name,omitempty"`
	Nickname        string             `json:"nickname,omitempty"`
	Email           string             `json:"email,omitempty"`
	Mobile          string             `json:"mobile,omitempty"`
	Gender          int                `json:"gender,omitempty"`
	Status          *ContactUserStatus `json:"status,omitempty"`
	DepartmentIDs   []string           `json:"department_ids,omitempty"`
	LeaderUserID    string             `json:"leader_user_id,omitempty"`
	City            string             `json:"city,omitempty"`
	Country         string             `json:"country,omitempty"`
	WorkStation     string             `json:"work_station,omitempty"`
	JoinTime        int64              `json:"join_time,omitempty"`
	EmployeeNo      string             `json:"employee_no,omitempty"`
	EmployeeType    int                `json:"employee_type,omitempty"`
	JobTitle        string             `json:"job_title,omitempty"`
	EnterpriseEmail string             `json:"enterprise_email,omitempty"`
}

// DepartmentI18nName represents internationalized department names
type DepartmentI18nName struct {
	ZhCn string `json:"zh_cn,omitempty"`
	JaJp string `json:"ja_jp,omitempty"`
	EnUs string `json:"en_us,omitempty"`
}

// DepartmentStatus represents a department's status
type DepartmentStatus struct {
	IsDeleted bool `json:"is_deleted,omitempty"`
}

// Department represents a department from the Contacts API
type Department struct {
	Name               string              `json:"name,omitempty"`
	I18nName           *DepartmentI18nName `json:"i18n_name,omitempty"`
	ParentDepartmentID string              `json:"parent_department_id,omitempty"`
	DepartmentID       string              `json:"department_id,omitempty"`
	OpenDepartmentID   string              `json:"open_department_id,omitempty"`
	LeaderUserID       string              `json:"leader_user_id,omitempty"`
	ChatID             string              `json:"chat_id,omitempty"`
	Order              string              `json:"order,omitempty"`
	MemberCount        int                 `json:"member_count,omitempty"`
	Status             *DepartmentStatus   `json:"status,omitempty"`
}

// --- Contact API Response Types ---

// GetUserResponse is the response from GET /contact/v3/users/:user_id
type GetUserResponse struct {
	BaseResponse
	Data struct {
		User *ContactUser `json:"user,omitempty"`
	} `json:"data,omitempty"`
}

// FindByDepartmentResponse is the response from GET /contact/v3/users/find_by_department
type FindByDepartmentResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool          `json:"has_more"`
		PageToken string        `json:"page_token,omitempty"`
		Items     []ContactUser `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// GetDepartmentResponse is the response from GET /contact/v3/departments/:department_id
type GetDepartmentResponse struct {
	BaseResponse
	Data struct {
		Department *Department `json:"department,omitempty"`
	} `json:"data,omitempty"`
}

// SearchDepartmentsResponse is the response from POST /contact/v3/departments/search
type SearchDepartmentsResponse struct {
	BaseResponse
	Data struct {
		Items     []Department `json:"items,omitempty"`
		PageToken string       `json:"page_token,omitempty"`
		HasMore   bool         `json:"has_more"`
	} `json:"data,omitempty"`
}

// SearchUserAvatar represents user avatar information from search
type SearchUserAvatar struct {
	Avatar72     string `json:"avatar_72,omitempty"`
	Avatar240    string `json:"avatar_240,omitempty"`
	Avatar640    string `json:"avatar_640,omitempty"`
	AvatarOrigin string `json:"avatar_origin,omitempty"`
}

// SearchUserResult represents a user from the search API
type SearchUserResult struct {
	Avatar        *SearchUserAvatar `json:"avatar,omitempty"`
	DepartmentIDs []string          `json:"department_ids,omitempty"`
	Name          string            `json:"name,omitempty"`
	OpenID        string            `json:"open_id,omitempty"`
	UserID        string            `json:"user_id,omitempty"`
}

// SearchUsersResponse is the response from GET /search/v1/user
type SearchUsersResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool               `json:"has_more"`
		PageToken string             `json:"page_token,omitempty"`
		Users     []SearchUserResult `json:"users,omitempty"`
	} `json:"data,omitempty"`
}

// --- Contact CLI Output Types ---

// OutputContact is the simplified contact format for CLI output
type OutputContact struct {
	UserID     string `json:"user_id"`
	OpenID     string `json:"open_id,omitempty"`
	Name       string `json:"name"`
	EnName     string `json:"en_name,omitempty"`
	Email      string `json:"email,omitempty"`
	JobTitle   string `json:"job_title,omitempty"`
	Department string `json:"department,omitempty"` // Primary department name
}

// OutputContactList is the list contacts response for CLI
type OutputContactList struct {
	Contacts []OutputContact `json:"contacts"`
	Count    int             `json:"count"`
	HasMore  bool            `json:"has_more,omitempty"`
}

// OutputDepartment is the simplified department format for CLI output
type OutputDepartment struct {
	DepartmentID string `json:"department_id"`
	Name         string `json:"name"`
	MemberCount  int    `json:"member_count,omitempty"`
}

// OutputDepartmentList is the list departments response for CLI
type OutputDepartmentList struct {
	Departments []OutputDepartment `json:"departments"`
	Count       int                `json:"count"`
	HasMore     bool               `json:"has_more,omitempty"`
}

// --- Document Types ---

// Document represents a Lark document
type Document struct {
	DocumentID string `json:"document_id"`
	RevisionID int    `json:"revision_id"`
	Title      string `json:"title"`
}

// TextLink represents a hyperlink on a text element
type TextLink struct {
	URL string `json:"url"`
}

// TextElementStyle represents text styling
type TextElementStyle struct {
	Bold            bool      `json:"bold,omitempty"`
	Italic          bool      `json:"italic,omitempty"`
	Strikethrough   bool      `json:"strikethrough,omitempty"`
	Underline       bool      `json:"underline,omitempty"`
	InlineCode      bool      `json:"inline_code,omitempty"`
	BackgroundColor int       `json:"background_color,omitempty"`
	TextColor       int       `json:"text_color,omitempty"`
	Link            *TextLink `json:"link,omitempty"`
}

// TextRun represents a text run element
type TextRun struct {
	Content          string            `json:"content,omitempty"`
	TextElementStyle *TextElementStyle `json:"text_element_style,omitempty"`
}

// MentionUser represents an @user element
type MentionUser struct {
	UserID           string            `json:"user_id,omitempty"`
	TextElementStyle *TextElementStyle `json:"text_element_style,omitempty"`
}

// MentionDoc represents an @document element
type MentionDoc struct {
	Token            string            `json:"token,omitempty"`
	ObjType          int               `json:"obj_type,omitempty"`
	URL              string            `json:"url,omitempty"`
	Title            string            `json:"title,omitempty"`
	TextElementStyle *TextElementStyle `json:"text_element_style,omitempty"`
}

// TextElement represents a text element within a block
type TextElement struct {
	TextRun     *TextRun     `json:"text_run,omitempty"`
	MentionUser *MentionUser `json:"mention_user,omitempty"`
	MentionDoc  *MentionDoc  `json:"mention_doc,omitempty"`
}

// TextStyle represents text block styling
type TextStyle struct {
	Align    int  `json:"align,omitempty"`
	Done     bool `json:"done,omitempty"`
	Folded   bool `json:"folded,omitempty"`
	Language int  `json:"language,omitempty"`
	Wrap     bool `json:"wrap,omitempty"`
}

// TextBlock represents text content in a block
type TextBlock struct {
	Style    *TextStyle    `json:"style,omitempty"`
	Elements []TextElement `json:"elements,omitempty"`
}

// ImageBlock represents an image block in a document
type ImageBlock struct {
	Token  string `json:"token,omitempty"`  // Image token for downloading
	Width  int    `json:"width,omitempty"`  // Image width in px
	Height int    `json:"height,omitempty"` // Image height in px
	Align  int    `json:"align,omitempty"`  // Alignment: 1=left, 2=center, 3=right
}

// DividerBlock represents a divider (horizontal rule) in a document
type DividerBlock struct{}

// TableBlock represents a table block (block_type 31)
type TableBlock struct {
	Property *TableProperty `json:"property,omitempty"`
	Cells    []string       `json:"cells,omitempty"`
}

// TableProperty defines table dimensions and layout
type TableProperty struct {
	RowSize      int   `json:"row_size,omitempty"`
	ColumnSize   int   `json:"column_size,omitempty"`
	ColumnWidth  []int `json:"column_width,omitempty"`
	HeaderRow    bool  `json:"header_row,omitempty"`
	HeaderColumn bool  `json:"header_column,omitempty"`
}

// TableCellBlock represents a table cell (block_type 32) - content is in children
type TableCellBlock struct{}

// DocumentBlock represents a block in a document
type DocumentBlock struct {
	BlockID   string          `json:"block_id,omitempty"`
	ParentID  string          `json:"parent_id,omitempty"`
	Children  []string        `json:"children,omitempty"`
	BlockType int             `json:"block_type"`
	Page      *TextBlock      `json:"page,omitempty"`
	Text      *TextBlock      `json:"text,omitempty"`
	Heading1  *TextBlock      `json:"heading1,omitempty"`
	Heading2  *TextBlock      `json:"heading2,omitempty"`
	Heading3  *TextBlock      `json:"heading3,omitempty"`
	Heading4  *TextBlock      `json:"heading4,omitempty"`
	Heading5  *TextBlock      `json:"heading5,omitempty"`
	Heading6  *TextBlock      `json:"heading6,omitempty"`
	Heading7  *TextBlock      `json:"heading7,omitempty"`
	Heading8  *TextBlock      `json:"heading8,omitempty"`
	Heading9  *TextBlock      `json:"heading9,omitempty"`
	Bullet    *TextBlock      `json:"bullet,omitempty"`
	Ordered   *TextBlock      `json:"ordered,omitempty"`
	Code      *TextBlock      `json:"code,omitempty"`
	Quote     *TextBlock      `json:"quote,omitempty"`
	TodoBlock *TextBlock      `json:"todo,omitempty"`
	Divider   *DividerBlock   `json:"divider,omitempty"`
	Image     *ImageBlock     `json:"image,omitempty"`
	Table     *TableBlock     `json:"table,omitempty"`
	TableCell *TableCellBlock `json:"table_cell,omitempty"`
	Callout   *TextBlock      `json:"callout,omitempty"`
	// Sheet is set on block_type 30 (embedded spreadsheet). Token is
	// "<spreadsheetToken>_<sheetId>".
	Sheet *SheetBlock `json:"sheet,omitempty"`
	// CommentIDs lists comments anchored on this block.
	CommentIDs []string `json:"comment_ids,omitempty"`
}

// SheetBlock is the payload of an embedded sheet block.
type SheetBlock struct {
	Token string `json:"token,omitempty"`
}

// --- Document API Response Types ---

// DocumentResponse is the response from GET /docx/v1/documents/:document_id
type DocumentResponse struct {
	BaseResponse
	Data struct {
		Document *Document `json:"document,omitempty"`
	} `json:"data,omitempty"`
}

// DocumentBlocksResponse is the response from GET /docx/v1/documents/:document_id/blocks
type DocumentBlocksResponse struct {
	BaseResponse
	Data struct {
		Items     []DocumentBlock `json:"items,omitempty"`
		HasMore   bool            `json:"has_more"`
		PageToken string          `json:"page_token,omitempty"`
	} `json:"data,omitempty"`
}

// DocumentContentResponse is the response from GET /docs/v1/content
type DocumentContentResponse struct {
	BaseResponse
	Data struct {
		Content string `json:"content,omitempty"`
	} `json:"data,omitempty"`
}

// --- Document Write Types ---

// CreateDocumentRequest is the request body for POST /docx/v1/documents
type CreateDocumentRequest struct {
	Title       string `json:"title,omitempty"`
	FolderToken string `json:"folder_token,omitempty"`
}

// CreateBlockChildrenRequest is the request body for creating block children
type CreateBlockChildrenRequest struct {
	Children []DocumentBlock `json:"children"`
	Index    int             `json:"index"`
}

// CreateBlockChildrenResponse is the response from creating block children
type CreateBlockChildrenResponse struct {
	BaseResponse
	Data struct {
		Children           []DocumentBlock `json:"children,omitempty"`
		DocumentRevisionID int             `json:"document_revision_id,omitempty"`
		ClientToken        string          `json:"client_token,omitempty"`
	} `json:"data,omitempty"`
}

// CreateDescendantsRequest is the request body for
// POST /docx/v1/documents/:document_id/blocks/:block_id/descendant
type CreateDescendantsRequest struct {
	ChildrenID  []string        `json:"children_id"`
	Descendants []DocumentBlock `json:"descendants"`
	Index       int             `json:"index"`
}

// CreateDescendantsResponse is the response from creating a block tree
type CreateDescendantsResponse struct {
	BaseResponse
	Data struct {
		Children           []DocumentBlock `json:"children,omitempty"`
		DocumentRevisionID int             `json:"document_revision_id,omitempty"`
	} `json:"data,omitempty"`
}

// DeleteBlocksRequest is the request body for batch deleting block children
type DeleteBlocksRequest struct {
	StartIndex int `json:"start_index"`
	EndIndex   int `json:"end_index"`
}

// DeleteBlocksResponse is the response from batch deleting blocks
type DeleteBlocksResponse struct {
	BaseResponse
	Data struct {
		DocumentRevisionID int `json:"document_revision_id,omitempty"`
	} `json:"data,omitempty"`
}

// UpdateBlockRequest is the request body for PATCH /docx/v1/documents/{id}/blocks/{block_id}
// The Lark API uses update_text_elements for ALL text-based block types (text, headings, bullet, etc.)
type UpdateBlockRequest struct {
	UpdateTextElements *TextBlock           `json:"update_text_elements,omitempty"`
	ReplaceImage       *ReplaceImageRequest `json:"replace_image,omitempty"`
}

// ReplaceImageRequest binds an uploaded media file_token to an existing
// image block (block_type 27), via PATCH .../blocks/{block_id}.
type ReplaceImageRequest struct {
	Token  string `json:"token"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Align  int    `json:"align,omitempty"`
}

// ConvertToUpdateRequest converts a DocumentBlock to an UpdateBlockRequest.
// The Lark API uses a single update_text_elements field for all text-based blocks.
func ConvertToUpdateRequest(block DocumentBlock) UpdateBlockRequest {
	var req UpdateBlockRequest
	switch {
	case block.Text != nil:
		req.UpdateTextElements = block.Text
	case block.Heading1 != nil:
		req.UpdateTextElements = block.Heading1
	case block.Heading2 != nil:
		req.UpdateTextElements = block.Heading2
	case block.Heading3 != nil:
		req.UpdateTextElements = block.Heading3
	case block.Heading4 != nil:
		req.UpdateTextElements = block.Heading4
	case block.Heading5 != nil:
		req.UpdateTextElements = block.Heading5
	case block.Heading6 != nil:
		req.UpdateTextElements = block.Heading6
	case block.Heading7 != nil:
		req.UpdateTextElements = block.Heading7
	case block.Heading8 != nil:
		req.UpdateTextElements = block.Heading8
	case block.Heading9 != nil:
		req.UpdateTextElements = block.Heading9
	case block.Bullet != nil:
		req.UpdateTextElements = block.Bullet
	case block.Ordered != nil:
		req.UpdateTextElements = block.Ordered
	case block.Code != nil:
		req.UpdateTextElements = block.Code
	case block.Quote != nil:
		req.UpdateTextElements = block.Quote
	case block.TodoBlock != nil:
		req.UpdateTextElements = block.TodoBlock
	}
	return req
}

// UpdateBlockResponse is the response from updating a block
type UpdateBlockResponse struct {
	BaseResponse
	Data struct {
		Block              DocumentBlock `json:"block,omitempty"`
		DocumentRevisionID int           `json:"document_revision_id,omitempty"`
	} `json:"data,omitempty"`
}

// OutputDocumentDelete is the delete blocks response for CLI
type OutputDocumentDelete struct {
	Success            bool     `json:"success"`
	DocumentRevisionID int      `json:"document_revision_id"`
	DeletedBlockIDs    []string `json:"deleted_block_ids"`
}

// OutputDocumentUpdate is the update block response for CLI
type OutputDocumentUpdate struct {
	Success            bool          `json:"success"`
	DocumentRevisionID int           `json:"document_revision_id"`
	Block              DocumentBlock `json:"block,omitempty"`
}

// OutputDriveTrash is the trash file response for CLI
type OutputDriveTrash struct {
	Success   bool   `json:"success"`
	FileToken string `json:"file_token"`
	Type      string `json:"type"`
}

// OutputDocumentCreate is the create document response for CLI
type OutputDocumentCreate struct {
	Success    bool   `json:"success"`
	DocumentID string `json:"document_id"`
	RevisionID int    `json:"revision_id"`
	Title      string `json:"title"`
}

// OutputDocumentAppend is the append blocks response for CLI
type OutputDocumentAppend struct {
	Success            bool            `json:"success"`
	DocumentRevisionID int             `json:"document_revision_id"`
	Blocks             []DocumentBlock `json:"blocks,omitempty"`
}

// --- Document CLI Output Types ---

// OutputDocumentContent is the document content response for CLI
type OutputDocumentContent struct {
	DocumentID string `json:"document_id"`
	Title      string `json:"title,omitempty"`
	Content    string `json:"content"`
}

// OutputDocumentBlocks is the document blocks response for CLI
type OutputDocumentBlocks struct {
	DocumentID string          `json:"document_id"`
	Title      string          `json:"title,omitempty"`
	BlockCount int             `json:"block_count"`
	Blocks     []DocumentBlock `json:"blocks"`
}

// --- Media Types ---

// TmpDownloadURL represents a temporary download URL for a media file
type TmpDownloadURL struct {
	FileToken      string `json:"file_token"`
	TmpDownloadURL string `json:"tmp_download_url"`
}

// MediaTempDownloadURLResponse is the response from GET /drive/v1/medias/batch_get_tmp_download_url
type MediaTempDownloadURLResponse struct {
	BaseResponse
	Data struct {
		TmpDownloadURLs []TmpDownloadURL `json:"tmp_download_urls"`
	} `json:"data,omitempty"`
}

// --- Wiki Types ---

// WikiNode represents a wiki node from the Wiki API
type WikiNode struct {
	SpaceID         string `json:"space_id"`
	NodeToken       string `json:"node_token"`
	ObjToken        string `json:"obj_token"`
	ObjType         string `json:"obj_type"`
	ParentNodeToken string `json:"parent_node_token"`
	NodeType        string `json:"node_type"`
	OriginNodeToken string `json:"origin_node_token"`
	OriginSpaceID   string `json:"origin_space_id"`
	HasChild        bool   `json:"has_child"`
	Title           string `json:"title"`
	ObjCreateTime   string `json:"obj_create_time"`
	ObjEditTime     string `json:"obj_edit_time"`
	NodeCreateTime  string `json:"node_create_time"`
	Creator         string `json:"creator"`
	Owner           string `json:"owner"`
}

// WikiNodeResponse is the response from GET /wiki/v2/spaces/get_node
type WikiNodeResponse struct {
	BaseResponse
	Data struct {
		Node *WikiNode `json:"node,omitempty"`
	} `json:"data,omitempty"`
}

// OutputWikiNode is the wiki node response for CLI
type OutputWikiNode struct {
	NodeToken string `json:"node_token"`
	ObjToken  string `json:"obj_token"`
	ObjType   string `json:"obj_type"`
	Title     string `json:"title"`
	SpaceID   string `json:"space_id"`
	NodeType  string `json:"node_type"`
	HasChild  bool   `json:"has_child"`
}

// ListWikiChildrenResponse is the response from GET /wiki/v2/spaces/:space_id/nodes
type ListWikiChildrenResponse struct {
	BaseResponse
	Data struct {
		Items     []WikiNode `json:"items,omitempty"`
		PageToken string     `json:"page_token,omitempty"`
		HasMore   bool       `json:"has_more"`
	} `json:"data,omitempty"`
}

// OutputWikiChildren is the wiki children response for CLI
type OutputWikiChildren struct {
	ParentNodeToken string           `json:"parent_node_token"`
	SpaceID         string           `json:"space_id"`
	Children        []OutputWikiNode `json:"children"`
	Count           int              `json:"count"`
}

// WikiSearchRequest is the request body for POST /wiki/v2/nodes/search
type WikiSearchRequest struct {
	Query     string `json:"query"`
	SpaceID   string `json:"space_id,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	PageToken string `json:"page_token,omitempty"`
	PageSize  int    `json:"page_size,omitempty"`
}

// WikiSearchItem represents a wiki node from search results
type WikiSearchItem struct {
	NodeID   string `json:"node_id"`
	SpaceID  string `json:"space_id"`
	ObjType  int    `json:"obj_type"`
	ObjToken string `json:"obj_token"`
	Title    string `json:"title"`
	URL      string `json:"url"`
}

// WikiSearchResponse is the response from POST /wiki/v2/nodes/search
type WikiSearchResponse struct {
	BaseResponse
	Data struct {
		Items     []WikiSearchItem `json:"items,omitempty"`
		PageToken string           `json:"page_token,omitempty"`
		HasMore   bool             `json:"has_more"`
	} `json:"data"`
}

// OutputWikiSearchResult is the wiki search response for CLI
type OutputWikiSearchResult struct {
	Query   string                 `json:"query"`
	SpaceID string                 `json:"space_id,omitempty"`
	Results []OutputWikiSearchItem `json:"results"`
	Count   int                    `json:"count"`
}

// OutputWikiSearchItem is a search result item for CLI output
type OutputWikiSearchItem struct {
	NodeID   string `json:"node_id"`
	ObjToken string `json:"obj_token"`
	ObjType  string `json:"obj_type"` // Human-readable type
	Title    string `json:"title"`
	URL      string `json:"url"`
	SpaceID  string `json:"space_id"`
}

// --- Folder/Drive Types ---

// ShortcutInfo contains information about a shortcut's target
type ShortcutInfo struct {
	TargetType  string `json:"target_type"`
	TargetToken string `json:"target_token"`
}

// FolderItem represents an item in a Lark Drive folder
type FolderItem struct {
	Token        string        `json:"token"`
	Name         string        `json:"name"`
	Type         string        `json:"type"`
	ParentToken  string        `json:"parent_token"`
	URL          string        `json:"url"`
	ShortcutInfo *ShortcutInfo `json:"shortcut_info,omitempty"`
	CreatedTime  string        `json:"created_time,omitempty"`
	ModifiedTime string        `json:"modified_time,omitempty"`
	OwnerID      string        `json:"owner_id,omitempty"`
}

// ListFolderItemsResponse is the API response for listing folder items
type ListFolderItemsResponse struct {
	BaseResponse
	Data struct {
		Files         []FolderItem `json:"files"`
		NextPageToken string       `json:"next_page_token,omitempty"`
		HasMore       bool         `json:"has_more"`
	} `json:"data"`
}

// OutputFolderItem is the CLI output format for a folder item
type OutputFolderItem struct {
	Token        string        `json:"token"`
	Name         string        `json:"name"`
	Type         string        `json:"type"`
	ParentToken  string        `json:"parent_token,omitempty"`
	URL          string        `json:"url,omitempty"`
	ShortcutInfo *ShortcutInfo `json:"shortcut_info,omitempty"`
	CreatedTime  string        `json:"created_time,omitempty"`
	ModifiedTime string        `json:"modified_time,omitempty"`
	OwnerID      string        `json:"owner_id,omitempty"`
}

// OutputFolderItemsList is the CLI output for listing folder items
type OutputFolderItemsList struct {
	FolderToken string             `json:"folder_token,omitempty"`
	Items       []OutputFolderItem `json:"items"`
	Count       int                `json:"count"`
}

// --- Drive Metadata Types ---

type DriveMetaRequest struct {
	RequestDocs []DriveMetaRequestDoc `json:"request_docs"`
	WithURL     bool                  `json:"with_url"`
}

type DriveMetaRequestDoc struct {
	DocToken string `json:"doc_token"`
	DocType  string `json:"doc_type"`
}

type DriveMetaResponse struct {
	BaseResponse
	Data struct {
		Metas []DriveMetaItem `json:"metas"`
	} `json:"data"`
}

type DriveMetaItem struct {
	DocToken         string `json:"doc_token"`
	DocType          string `json:"doc_type"`
	Title            string `json:"title"`
	OwnerID          string `json:"owner_id"`
	CreateTime       string `json:"create_time"`
	LatestModifyUser string `json:"latest_modify_user"`
	LatestModifyTime string `json:"latest_modify_time"`
	URL              string `json:"url"`
}

type OutputDriveInfo struct {
	Token            string `json:"token"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	OwnerID          string `json:"owner_id"`
	CreateTime       string `json:"create_time"`
	LatestModifyUser string `json:"latest_modify_user,omitempty"`
	LatestModifyTime string `json:"latest_modify_time"`
	URL              string `json:"url"`
}

type RenameDriveFileRequest struct {
	Name string `json:"name"`
}

type OutputDriveRename struct {
	Success   bool   `json:"success"`
	FileToken string `json:"file_token"`
	Type      string `json:"type"`
	Title     string `json:"title"`
}

// --- Create Folder Types ---

type CreateFolderRequest struct {
	Name        string `json:"name"`
	FolderToken string `json:"folder_token"`
}

type CreateFolderResponse struct {
	BaseResponse
	Data struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	} `json:"data"`
}

type OutputCreateFolder struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	URL   string `json:"url"`
}

// --- Document Comment Types ---

// CommentReplyElement represents an element in a comment reply
type CommentReplyElement struct {
	Type    string `json:"type,omitempty"`
	TextRun *struct {
		Text string `json:"text,omitempty"`
	} `json:"text_run,omitempty"`
	DocsLink *struct {
		URL string `json:"url,omitempty"`
	} `json:"docs_link,omitempty"`
	Person *struct {
		UserID string `json:"user_id,omitempty"`
	} `json:"person,omitempty"`
}

// CommentReply represents a reply within a comment
type CommentReply struct {
	ReplyID    string `json:"reply_id,omitempty"`
	UserID     string `json:"user_id,omitempty"`
	CreateTime int64  `json:"create_time,omitempty"`
	UpdateTime int64  `json:"update_time,omitempty"`
	Content    struct {
		Elements []CommentReplyElement `json:"elements,omitempty"`
	} `json:"content,omitempty"`
}

// DocumentComment represents a comment on a document
type DocumentComment struct {
	CommentID    string `json:"comment_id,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	CreateTime   int64  `json:"create_time,omitempty"`
	UpdateTime   int64  `json:"update_time,omitempty"`
	IsSolved     bool   `json:"is_solved,omitempty"`
	SolvedTime   int64  `json:"solved_time,omitempty"`
	SolverUserID string `json:"solver_user_id,omitempty"`
	IsWhole      bool   `json:"is_whole,omitempty"`
	Quote        string `json:"quote,omitempty"`
	ReplyList    struct {
		Replies []CommentReply `json:"replies,omitempty"`
	} `json:"reply_list,omitempty"`
}

// DocumentCommentsResponse is the response from GET /drive/v1/files/:file_token/comments
type DocumentCommentsResponse struct {
	BaseResponse
	Data struct {
		Items     []DocumentComment `json:"items,omitempty"`
		HasMore   bool              `json:"has_more"`
		PageToken string            `json:"page_token,omitempty"`
	} `json:"data,omitempty"`
}

// --- Document Comment CLI Output Types ---

// OutputCommentReply is the simplified reply format for CLI output
type OutputCommentReply struct {
	ReplyID    string `json:"reply_id"`
	UserID     string `json:"user_id"`
	UserName   string `json:"user_name,omitempty"`
	CreateTime string `json:"create_time"`
	Text       string `json:"text"`
}

// OutputDocumentComment is the simplified comment format for CLI output
type OutputDocumentComment struct {
	CommentID  string `json:"comment_id"`
	UserID     string `json:"user_id"`
	UserName   string `json:"user_name,omitempty"`
	CreateTime string `json:"create_time"`
	IsSolved   bool   `json:"is_solved"`
	IsWhole    bool   `json:"is_whole"`
	Quote      string `json:"quote,omitempty"`
	// BlockID is the document block the comment is anchored on (if known).
	BlockID string `json:"block_id,omitempty"`
	// BlockIndex is the block's position in document order (-1 if unanchored).
	BlockIndex *int `json:"block_index,omitempty"`
	// SheetToken is "<spreadsheetToken>_<sheetId>" when anchored on an embedded sheet.
	SheetToken string `json:"sheet_token,omitempty"`
	// Target marks the comment selected via --id/--around/URL comment_id.
	Target  bool                 `json:"target,omitempty"`
	Replies []OutputCommentReply `json:"replies,omitempty"`
}

// OutputDocumentComments is the document comments response for CLI
type OutputDocumentComments struct {
	FileToken string                  `json:"file_token"`
	Comments  []OutputDocumentComment `json:"comments"`
	Count     int                     `json:"count"`
}

// --- Message Types ---

// MessageSender represents the sender of a message
type MessageSender struct {
	ID         string `json:"id,omitempty"`
	IDType     string `json:"id_type,omitempty"`     // open_id, app_id
	SenderType string `json:"sender_type,omitempty"` // user, app, anonymous, unknown
	TenantKey  string `json:"tenant_key,omitempty"`
}

// MessageBody represents the content of a message
type MessageBody struct {
	Content string `json:"content,omitempty"` // JSON string of message content
}

// MessageMention represents a mentioned user or bot in a message
type MessageMention struct {
	Key       string `json:"key,omitempty"`     // e.g., "@_user_1"
	ID        string `json:"id,omitempty"`      // open_id of mentioned user/bot
	IDType    string `json:"id_type,omitempty"` // currently only "open_id"
	Name      string `json:"name,omitempty"`    // Name of mentioned user/bot
	TenantKey string `json:"tenant_key,omitempty"`
}

// Message represents a message from the IM API
type Message struct {
	MessagePosition       string           `json:"message_position,omitempty"`
	ThreadMessagePosition string           `json:"thread_message_position,omitempty"` // Position inside the thread (-1 for the root)
	MessageID             string           `json:"message_id,omitempty"`
	RootID                string           `json:"root_id,omitempty"`     // Root message ID for replies
	ParentID              string           `json:"parent_id,omitempty"`   // Parent message ID for replies
	ThreadID              string           `json:"thread_id,omitempty"`   // Thread ID if in a thread
	MsgType               string           `json:"msg_type,omitempty"`    // text, post, image, file, audio, media, sticker, interactive, share_chat, share_user
	CreateTime            string           `json:"create_time,omitempty"` // Unix ms timestamp
	UpdateTime            string           `json:"update_time,omitempty"` // Unix ms timestamp
	Deleted               bool             `json:"deleted,omitempty"`     // Whether message is deleted/recalled
	Updated               bool             `json:"updated,omitempty"`     // Whether message is updated
	ChatID                string           `json:"chat_id,omitempty"`     // Group ID
	Sender                *MessageSender   `json:"sender,omitempty"`
	Body                  *MessageBody     `json:"body,omitempty"`
	Mentions              []MessageMention `json:"mentions,omitempty"`
	UpperMessageID        string           `json:"upper_message_id,omitempty"` // For combined/forwarded messages
}

// ReactionType represents a reaction resource type
type ReactionType struct {
	EmojiType string `json:"emoji_type,omitempty"`
}

// ReactionOperator represents the operator info for a reaction
type ReactionOperator struct {
	OperatorID   string `json:"operator_id,omitempty"`
	OperatorType string `json:"operator_type,omitempty"`
}

// MessageReaction represents a reaction on a message
type MessageReaction struct {
	ReactionID   string            `json:"reaction_id,omitempty"`
	ReactionType *ReactionType     `json:"reaction_type,omitempty"`
	Operator     *ReactionOperator `json:"operator,omitempty"`
	ActionTime   string            `json:"action_time,omitempty"`
}

// --- Message API Response Types ---

// MessageListResponse is the response from GET /im/v1/messages
type MessageListResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool      `json:"has_more"`
		PageToken string    `json:"page_token,omitempty"`
		Items     []Message `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// AddMessageReactionRequest is the request body for POST /im/v1/messages/:message_id/reactions
type AddMessageReactionRequest struct {
	ReactionType ReactionType `json:"reaction_type"`
}

// AddMessageReactionResponse is the response from POST /im/v1/messages/:message_id/reactions
type AddMessageReactionResponse struct {
	BaseResponse
	Data *MessageReaction `json:"data,omitempty"`
}

// DeleteMessageReactionResponse is the response from DELETE /im/v1/messages/:message_id/reactions/:reaction_id
type DeleteMessageReactionResponse struct {
	BaseResponse
	Data *MessageReaction `json:"data,omitempty"`
}

// MessageReactionListResponse is the response from GET /im/v1/messages/:message_id/reactions
type MessageReactionListResponse struct {
	BaseResponse
	Data struct {
		Items     []MessageReaction `json:"items,omitempty"`
		HasMore   bool              `json:"has_more"`
		PageToken string            `json:"page_token,omitempty"`
	} `json:"data,omitempty"`
}

// --- Message CLI Output Types ---

// OutputMessageSender is the simplified sender format for CLI output
type OutputMessageSender struct {
	ID   string `json:"id"`
	Type string `json:"type"`           // user, app, anonymous, unknown
	Name string `json:"name,omitempty"` // resolved display name
}

// OutputMessageMention is the simplified mention format for CLI output
type OutputMessageMention struct {
	Key  string `json:"key"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OutputMessage is the simplified message format for CLI output
type OutputMessage struct {
	MessageID  string                 `json:"message_id"`
	MsgType    string                 `json:"msg_type"`
	Content    string                 `json:"content"`
	Sender     *OutputMessageSender   `json:"sender,omitempty"`
	CreateTime string                 `json:"create_time"`
	Mentions   []OutputMessageMention `json:"mentions,omitempty"`
	IsReply    bool                   `json:"is_reply,omitempty"`
	ThreadID   string                 `json:"thread_id,omitempty"`
	Deleted    bool                   `json:"deleted,omitempty"`
	ChatID     string                 `json:"chat_id,omitempty"`
	RootID     string                 `json:"root_id,omitempty"`
	ParentID   string                 `json:"parent_id,omitempty"`
	Context    *MessageReadContext    `json:"context,omitempty"`
}

// MessageReadContext mirrors the reaction and thread context shown beside a
// message in the Lark client.
type MessageReadContext struct {
	Reactions []MessageReactionSummary `json:"reactions,omitempty"`
	Thread    *MessageThreadPreview    `json:"thread,omitempty"`
}

// MessageReactionSummary groups the people who used the same emoji reaction.
type MessageReactionSummary struct {
	EmojiType string   `json:"emoji_type"`
	Count     int      `json:"count"`
	Operators []string `json:"operators,omitempty"`
}

// MessageThreadPreview contains the exact reply count and a short preview of
// the latest replies in a thread.
type MessageThreadPreview struct {
	ReplyCount int                        `json:"reply_count"`
	Preview    []MessageThreadPreviewItem `json:"preview,omitempty"`
}

type MessageThreadPreviewItem struct {
	Sender  string `json:"sender"`
	Content string `json:"content"`
}

// OutputMessageList is the message list response for CLI
type OutputMessageList struct {
	Messages []OutputMessage `json:"messages"`
	Count    int             `json:"count"`
	ChatID   string          `json:"chat_id"`
	Identity string          `json:"identity,omitempty"` // "user" or "bot": who the messages were read as
	HasMore  bool            `json:"has_more,omitempty"` // Older or newer messages were left out by the limit
}

// OutputMessageReaction is the simplified reaction format for CLI output
type OutputMessageReaction struct {
	Success      bool   `json:"success"`
	MessageID    string `json:"message_id"`
	ReactionType string `json:"reaction_type"`
	ReactionID   string `json:"reaction_id"`
	EmojiType    string `json:"emoji_type,omitempty"`
}

// OutputMessageReactionItem is a reaction entry for CLI output
type OutputMessageReactionItem struct {
	ReactionID   string `json:"reaction_id"`
	EmojiType    string `json:"emoji_type"`
	OperatorID   string `json:"operator_id,omitempty"`
	OperatorType string `json:"operator_type,omitempty"`
	ActionTime   string `json:"action_time,omitempty"`
}

// OutputMessageReactionList is the reaction list response for CLI
type OutputMessageReactionList struct {
	MessageID string                      `json:"message_id"`
	Reactions []OutputMessageReactionItem `json:"reactions"`
	Count     int                         `json:"count"`
}

// --- Send Message Types ---

// SendMessageRequest is the request body for POST /im/v1/messages
type SendMessageRequest struct {
	ReceiveID string `json:"receive_id"`
	MsgType   string `json:"msg_type"` // text, post
	Content   string `json:"content"`  // JSON string
}

// ReplyMessageRequest is the request body for POST /im/v1/messages/:message_id/reply
type ReplyMessageRequest struct {
	MsgType       string `json:"msg_type"` // text, post
	Content       string `json:"content"`  // JSON string
	RootID        string `json:"root_id,omitempty"`
	ReplyInThread bool   `json:"reply_in_thread,omitempty"`
}

// EditMessageRequest is the request body for PUT /im/v1/messages/:message_id
type EditMessageRequest struct {
	MsgType string `json:"msg_type"` // text, post
	Content string `json:"content"`  // JSON string
}

// UploadImageResponse is the response from POST /im/v1/images
type UploadImageResponse struct {
	BaseResponse
	Data struct {
		ImageKey string `json:"image_key"`
	} `json:"data,omitempty"`
}

// UploadFileResponse is the response from POST /im/v1/files
type UploadFileResponse struct {
	BaseResponse
	Data struct {
		FileKey string `json:"file_key"`
	} `json:"data,omitempty"`
}

// SendMessageResponse is the response from POST /im/v1/messages
type SendMessageResponse struct {
	BaseResponse
	Data struct {
		MessageID  string           `json:"message_id"`
		RootID     string           `json:"root_id,omitempty"`
		ParentID   string           `json:"parent_id,omitempty"`
		MsgType    string           `json:"msg_type"`
		CreateTime string           `json:"create_time"`
		UpdateTime string           `json:"update_time"`
		Deleted    bool             `json:"deleted"`
		Updated    bool             `json:"updated"`
		ChatID     string           `json:"chat_id"`
		Sender     *MessageSender   `json:"sender,omitempty"`
		Body       *MessageBody     `json:"body,omitempty"`
		Mentions   []MessageMention `json:"mentions,omitempty"`
	} `json:"data,omitempty"`
}

// OutputSendMessage is the simplified send message response for CLI
type OutputSendMessage struct {
	Success            bool   `json:"success"`
	MessageID          string `json:"message_id"`
	ChatID             string `json:"chat_id,omitempty"`
	CreateTime         string `json:"create_time"`
	ForwardedMessageID string `json:"forwarded_message_id,omitempty"` // the copy for the whole group
	GroupCopyError     string `json:"group_copy_error,omitempty"`     // the reply is out, the copy is not
}

// --- Chat Types ---

// Chat represents a chat/group from the IM API
type Chat struct {
	ChatID      string `json:"chat_id,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	OwnerID     string `json:"owner_id,omitempty"`
	OwnerIDType string `json:"owner_id_type,omitempty"`
	External    bool   `json:"external,omitempty"`
	TenantKey   string `json:"tenant_key,omitempty"`
	ChatStatus  string `json:"chat_status,omitempty"`
}

// SearchChatsResponse is the response from GET /im/v1/chats/search
type SearchChatsResponse struct {
	BaseResponse
	Data struct {
		Items     []Chat `json:"items,omitempty"`
		PageToken string `json:"page_token,omitempty"`
		HasMore   bool   `json:"has_more"`
	} `json:"data,omitempty"`
}

// --- Chat CLI Output Types ---

// OutputChat is the simplified chat format for CLI output
type OutputChat struct {
	ChatID      string `json:"chat_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OwnerID     string `json:"owner_id,omitempty"`
	External    bool   `json:"external,omitempty"`
	ChatStatus  string `json:"chat_status,omitempty"`
}

// OutputChatList is the chat list response for CLI
type OutputChatList struct {
	Chats []OutputChat `json:"chats"`
	Count int          `json:"count"`
	Query string       `json:"query,omitempty"`
}

// --- Minutes Types ---

// Minute represents a Lark Minutes recording
type Minute struct {
	Token      string `json:"token"`
	OwnerID    string `json:"owner_id"`
	CreateTime string `json:"create_time"` // Unix ms timestamp
	Title      string `json:"title"`
	Cover      string `json:"cover"`    // Cover image URL
	Duration   string `json:"duration"` // Duration in ms
	URL        string `json:"url"`      // Minutes link
}

// MinuteResponse is the response from GET /minutes/v1/minutes/:minute_token
type MinuteResponse struct {
	BaseResponse
	Data struct {
		Minute *Minute `json:"minute,omitempty"`
	} `json:"data,omitempty"`
}

// MinuteMediaResponse is the response from GET /minutes/v1/minutes/:minute_token/media
type MinuteMediaResponse struct {
	BaseResponse
	Data struct {
		DownloadURL string `json:"download_url"`
	} `json:"data,omitempty"`
}

// --- Minutes CLI Output Types ---

// OutputMinute is the simplified minute format for CLI output
type OutputMinute struct {
	Token           string `json:"token"`
	Title           string `json:"title"`
	OwnerID         string `json:"owner_id"`
	CreateTime      string `json:"create_time"`      // ISO 8601 format
	DurationSeconds int    `json:"duration_seconds"` // Duration in seconds
	DurationDisplay string `json:"duration_display"` // Human-readable duration
	URL             string `json:"url"`
}

// OutputMinuteMedia is the media download URL response for CLI
type OutputMinuteMedia struct {
	Token       string `json:"token"`
	DownloadURL string `json:"download_url"`
}

// OutputMinuteTranscript is the transcript export response for CLI
type OutputMinuteTranscript struct {
	Token   string `json:"token"`
	Format  string `json:"format"`
	Content string `json:"content,omitempty"`
	File    string `json:"file,omitempty"` // Output file path if written to file
}

// --- Document Search Types ---

// DocSearchRequest is the request body for POST /suite/docs-api/search/object
type DocSearchRequest struct {
	SearchKey string   `json:"search_key"`
	Count     int      `json:"count,omitempty"`
	Offset    int      `json:"offset,omitempty"`
	OwnerIDs  []string `json:"owner_ids,omitempty"`
	ChatIDs   []string `json:"chat_ids,omitempty"`
	DocsTypes []string `json:"docs_types,omitempty"`
}

// DocSearchEntity represents a document from search results
type DocSearchEntity struct {
	DocsToken string `json:"docs_token"`
	DocsType  string `json:"docs_type"`
	Title     string `json:"title"`
	OwnerID   string `json:"owner_id"`
}

// DocSearchResponse is the response from POST /suite/docs-api/search/object
type DocSearchResponse struct {
	BaseResponse
	Data struct {
		DocsEntities []DocSearchEntity `json:"docs_entities,omitempty"`
		HasMore      bool              `json:"has_more"`
		Total        int               `json:"total"`
	} `json:"data"`
}

// OutputDocSearchResult is the doc search response for CLI
type OutputDocSearchResult struct {
	Query   string                `json:"query"`
	Results []OutputDocSearchItem `json:"results"`
	Total   int                   `json:"total"`
	Count   int                   `json:"count"`
}

// OutputDocSearchItem is a search result item for CLI output
type OutputDocSearchItem struct {
	Token   string `json:"token"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	OwnerID string `json:"owner_id"`
}

// --- Spreadsheet/Sheets Types ---

// GridProperties represents the grid dimensions of a sheet
type GridProperties struct {
	FrozenRowCount    int `json:"frozen_row_count,omitempty"`
	FrozenColumnCount int `json:"frozen_column_count,omitempty"`
	RowCount          int `json:"row_count,omitempty"`
	ColumnCount       int `json:"column_count,omitempty"`
}

// Sheet represents a sheet within a spreadsheet
type Sheet struct {
	SheetID        string          `json:"sheet_id"`
	Title          string          `json:"title"`
	Index          int             `json:"index"`
	Hidden         bool            `json:"hidden,omitempty"`
	GridProperties *GridProperties `json:"grid_properties,omitempty"`
	ResourceType   string          `json:"resource_type,omitempty"`
}

// SheetValues represents cell data from a sheet
type SheetValues struct {
	Revision         int         `json:"revision,omitempty"`
	SpreadsheetToken string      `json:"spreadsheetToken,omitempty"`
	Range            string      `json:"range,omitempty"`
	ValueRange       *ValueRange `json:"valueRange,omitempty"`
}

// ValueRange represents a range of cell values
type ValueRange struct {
	MajorDimension string  `json:"majorDimension,omitempty"`
	Range          string  `json:"range,omitempty"`
	Revision       int     `json:"revision,omitempty"`
	Values         [][]any `json:"values,omitempty"`
}

// --- Spreadsheet API Response Types ---

// SpreadsheetSheetsResponse is the response from GET /sheets/v3/spreadsheets/:token/sheets/query
type SpreadsheetSheetsResponse struct {
	BaseResponse
	Data struct {
		Sheets []Sheet `json:"sheets,omitempty"`
	} `json:"data,omitempty"`
}

// SheetMetadataResponse is the response from GET /sheets/v3/spreadsheets/:token/sheets/:sheet_id
type SheetMetadataResponse struct {
	BaseResponse
	Data struct {
		Sheet *Sheet `json:"sheet,omitempty"`
	} `json:"data,omitempty"`
}

// SheetValuesResponse is the response from GET /sheets/v2/spreadsheets/:token/values/:range
type SheetValuesResponse struct {
	BaseResponse
	Data *SheetValues `json:"data,omitempty"`
}

// --- Spreadsheet CLI Output Types ---

// OutputSheetList is the list sheets response for CLI
type OutputSheetList struct {
	SpreadsheetToken string        `json:"spreadsheet_token"`
	Sheets           []OutputSheet `json:"sheets"`
	Count            int           `json:"count"`
}

// OutputSheet is the simplified sheet format for CLI output
type OutputSheet struct {
	SheetID     string `json:"sheet_id"`
	Title       string `json:"title"`
	Index       int    `json:"index"`
	Hidden      bool   `json:"hidden,omitempty"`
	RowCount    int    `json:"row_count,omitempty"`
	ColumnCount int    `json:"column_count,omitempty"`
}

// OutputSheetData is the sheet data response for CLI
type OutputSheetData struct {
	SpreadsheetToken string  `json:"spreadsheet_token"`
	SheetID          string  `json:"sheet_id"`
	Range            string  `json:"range"`
	RowCount         int     `json:"row_count"`
	ColumnCount      int     `json:"column_count"`
	Values           [][]any `json:"values"`
}

// --- Spreadsheet Data Validation Types ---

// SheetDataValidationOptions represents optional dropdown settings.
type SheetDataValidationOptions struct {
	MultipleValues     bool              `json:"multipleValues,omitempty"`
	HighlightValidData bool              `json:"highlightValidData,omitempty"`
	ColorValueMap      map[string]string `json:"colorValueMap,omitempty"`
	Colors             []string          `json:"colors,omitempty"`
}

// SheetDataValidation represents one dropdown validation definition.
type SheetDataValidation struct {
	Ranges             []string                    `json:"ranges,omitempty"`
	DataValidationID   int                         `json:"dataValidationId,omitempty"`
	DataValidationType string                      `json:"dataValidationType,omitempty"`
	ConditionValues    []string                    `json:"conditionValues,omitempty"`
	Options            *SheetDataValidationOptions `json:"options,omitempty"`
}

// SheetDataValidationQueryData is the response data from querying dropdown settings.
type SheetDataValidationQueryData struct {
	SpreadsheetToken string                `json:"spreadsheetToken,omitempty"`
	SheetID          string                `json:"sheetId,omitempty"`
	Revision         int                   `json:"revision,omitempty"`
	DataValidations  []SheetDataValidation `json:"dataValidations,omitempty"`
}

// SheetDataValidationQueryResponse is the response from
// GET /sheets/v2/spreadsheets/:token/dataValidation.
type SheetDataValidationQueryResponse struct {
	BaseResponse
	Data *SheetDataValidationQueryData `json:"data,omitempty"`
}

// SheetCreateDataValidationPayload is the request payload for creating a validation rule.
type SheetCreateDataValidationPayload struct {
	ConditionValues []string                    `json:"conditionValues,omitempty"`
	Options         *SheetDataValidationOptions `json:"options,omitempty"`
}

// SheetCreateDataValidationRequest is the request body for
// POST /sheets/v2/spreadsheets/:token/dataValidation.
type SheetCreateDataValidationRequest struct {
	Range              string                           `json:"range"`
	DataValidationType string                           `json:"dataValidationType"`
	DataValidation     SheetCreateDataValidationPayload `json:"dataValidation"`
}

// SheetDeleteDataValidationRange identifies one validation rule to remove.
type SheetDeleteDataValidationRange struct {
	SheetID          string `json:"sheetId"`
	DataValidationID int    `json:"dataValidationId"`
	Range            string `json:"range"`
}

// SheetDeleteDataValidationRequest is the request body for
// DELETE /sheets/v2/spreadsheets/:token/dataValidation.
type SheetDeleteDataValidationRequest struct {
	DataValidationRanges []SheetDeleteDataValidationRange `json:"dataValidationRanges"`
}

// SheetDeleteDataValidationRangeResult is one delete result entry.
type SheetDeleteDataValidationRangeResult struct {
	Msg          string `json:"msg,omitempty"`
	Range        string `json:"range,omitempty"`
	Success      bool   `json:"success,omitempty"`
	UpdatedCells int    `json:"updatedCells,omitempty"`
}

// SheetDeleteDataValidationData is the response data from deleting validation rules.
type SheetDeleteDataValidationData struct {
	RangeResults []SheetDeleteDataValidationRangeResult `json:"rangeResults,omitempty"`
}

// SheetDeleteDataValidationResponse is the response from
// DELETE /sheets/v2/spreadsheets/:token/dataValidation.
type SheetDeleteDataValidationResponse struct {
	BaseResponse
	Data *SheetDeleteDataValidationData `json:"data,omitempty"`
}

// OutputSheetValidation is the CLI response for dropdown validation queries.
type OutputSheetValidation struct {
	SpreadsheetToken   string                `json:"spreadsheet_token"`
	SheetID            string                `json:"sheet_id"`
	Range              string                `json:"range"`
	DataValidationType string                `json:"data_validation_type"`
	Revision           int                   `json:"revision"`
	DataValidations    []SheetDataValidation `json:"data_validations"`
	Count              int                   `json:"count"`
}

// OutputSheetValidationSet is the CLI response for creating a validation rule.
type OutputSheetValidationSet struct {
	Success          bool                  `json:"success"`
	SpreadsheetToken string                `json:"spreadsheet_token"`
	SheetID          string                `json:"sheet_id"`
	Range            string                `json:"range"`
	DataValidation   *SheetDataValidation  `json:"data_validation,omitempty"`
	DataValidations  []SheetDataValidation `json:"data_validations,omitempty"`
}

// OutputSheetValidationClear is the CLI response for deleting validation rules.
type OutputSheetValidationClear struct {
	Success          bool                                   `json:"success"`
	SpreadsheetToken string                                 `json:"spreadsheet_token"`
	SheetID          string                                 `json:"sheet_id"`
	Range            string                                 `json:"range"`
	Results          []SheetDeleteDataValidationRangeResult `json:"results,omitempty"`
}

// --- Spreadsheet Write Types ---

// SetSheetValuesRequest is the request body for PUT /sheets/v2/spreadsheets/:token/values
type SetSheetValuesRequest struct {
	ValueRange ValueRange `json:"valueRange"`
}

// SetSheetValuesData is the response data from setting sheet values
type SetSheetValuesData struct {
	SpreadsheetToken string `json:"spreadsheetToken,omitempty"`
	UpdatedRange     string `json:"updatedRange,omitempty"`
	UpdatedRows      int    `json:"updatedRows,omitempty"`
	UpdatedColumns   int    `json:"updatedColumns,omitempty"`
	UpdatedCells     int    `json:"updatedCells,omitempty"`
	Revision         int    `json:"revision,omitempty"`
}

// SetSheetValuesResponse is the response from PUT /sheets/v2/spreadsheets/:token/values
type SetSheetValuesResponse struct {
	BaseResponse
	Data *SetSheetValuesData `json:"data,omitempty"`
}

// OutputSheetWrite is the sheet write response for CLI
type OutputSheetWrite struct {
	Success        bool   `json:"success"`
	UpdatedRange   string `json:"updated_range"`
	UpdatedRows    int    `json:"updated_rows"`
	UpdatedColumns int    `json:"updated_columns"`
	UpdatedCells   int    `json:"updated_cells"`
	Revision       int    `json:"revision"`
}

// --- Bitable Types ---

// BitableTable represents a table in a Bitable app
type BitableTable struct {
	TableID  string `json:"table_id"`
	Name     string `json:"name"`
	Revision int    `json:"revision,omitempty"`
}

// BitableField represents a field (column) in a Bitable table
type BitableField struct {
	FieldID   string                `json:"field_id"`
	FieldName string                `json:"field_name"`
	Type      int                   `json:"type"`
	UIType    string                `json:"ui_type,omitempty"`
	IsPrimary bool                  `json:"is_primary,omitempty"`
	Property  *BitableFieldProperty `json:"property,omitempty"`
}

// BitableFieldProperty holds the parts of a field's property that form
// validation needs: select options and whether a person field takes several.
type BitableFieldProperty struct {
	Options  []BitableFieldOption `json:"options,omitempty"`
	Multiple *bool                `json:"multiple,omitempty"`
}

// BitableFieldOption is one option of a select field.
type BitableFieldOption struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

// BitableRecord represents a record (row) in a Bitable table
type BitableRecord struct {
	RecordID string         `json:"record_id"`
	Fields   map[string]any `json:"fields"`
}

// BitableTablesResponse is the API response for listing tables
type BitableTablesResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool           `json:"has_more"`
		PageToken string         `json:"page_token,omitempty"`
		Items     []BitableTable `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// BitableFieldsResponse is the API response for listing fields
type BitableFieldsResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool           `json:"has_more"`
		PageToken string         `json:"page_token,omitempty"`
		Items     []BitableField `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// BitableRecordsResponse is the API response for listing records
type BitableRecordsResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool            `json:"has_more"`
		PageToken string          `json:"page_token,omitempty"`
		Total     int             `json:"total,omitempty"`
		Items     []BitableRecord `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// --- Bitable CLI Output Types ---

// OutputBitableTableList is the list tables response for CLI
type OutputBitableTableList struct {
	AppToken string               `json:"app_token"`
	Tables   []OutputBitableTable `json:"tables"`
	Count    int                  `json:"count"`
}

// OutputBitableTable is the simplified table format for CLI output
type OutputBitableTable struct {
	TableID string `json:"table_id"`
	Name    string `json:"name"`
}

// OutputBitableFieldList is the list fields response for CLI
type OutputBitableFieldList struct {
	AppToken string               `json:"app_token"`
	TableID  string               `json:"table_id"`
	Fields   []OutputBitableField `json:"fields"`
	Count    int                  `json:"count"`
}

// OutputBitableField is the simplified field format for CLI output
type OutputBitableField struct {
	FieldID   string `json:"field_id"`
	FieldName string `json:"field_name"`
	Type      string `json:"type"`
	IsPrimary bool   `json:"is_primary,omitempty"`
}

// OutputBitableRecordList is the list records response for CLI
type OutputBitableRecordList struct {
	AppToken string                `json:"app_token"`
	TableID  string                `json:"table_id"`
	Records  []OutputBitableRecord `json:"records"`
	Total    int                   `json:"total,omitempty"`
	Count    int                   `json:"count"`
	HasMore  bool                  `json:"has_more"`
}

// OutputBitableRecord is the simplified record format for CLI output
type OutputBitableRecord struct {
	RecordID string         `json:"record_id"`
	Fields   map[string]any `json:"fields"`
}

// --- Spreadsheet Create Types ---

// CreateSpreadsheetRequest is the request body for POST /sheets/v3/spreadsheets
type CreateSpreadsheetRequest struct {
	Title       string `json:"title"`
	FolderToken string `json:"folder_token,omitempty"`
}

// SpreadsheetInfo is the spreadsheet info in create response
type SpreadsheetInfo struct {
	Title            string `json:"title"`
	FolderToken      string `json:"folder_token,omitempty"`
	URL              string `json:"url,omitempty"`
	SpreadsheetToken string `json:"spreadsheet_token"`
}

// CreateSpreadsheetResponse is the response from POST /sheets/v3/spreadsheets
type CreateSpreadsheetResponse struct {
	BaseResponse
	Data struct {
		Spreadsheet *SpreadsheetInfo `json:"spreadsheet,omitempty"`
	} `json:"data,omitempty"`
}

// OutputSpreadsheetCreate is the create spreadsheet response for CLI
type OutputSpreadsheetCreate struct {
	Success          bool   `json:"success"`
	SpreadsheetToken string `json:"spreadsheet_token"`
	Title            string `json:"title"`
	URL              string `json:"url"`
	FolderToken      string `json:"folder_token,omitempty"`
}

// --- Sheet Style Types ---

type SheetStyleFont struct {
	Bold bool `json:"bold,omitempty"`
}

type SheetStyle struct {
	Font      *SheetStyleFont `json:"font,omitempty"`
	Formatter string          `json:"formatter,omitempty"`
	WordWrap  *int            `json:"wordWrap,omitempty"`
	Clean     *bool           `json:"clean,omitempty"`
}

type SheetStyleItem struct {
	Ranges []string   `json:"ranges"`
	Style  SheetStyle `json:"style"`
}

type SheetStyleBatchUpdateRequest struct {
	Data []SheetStyleItem `json:"data"`
}

type SheetAppendStyleRequest struct {
	AppendStyle SheetAppendStylePayload `json:"appendStyle"`
}

type SheetAppendStylePayload struct {
	Range string     `json:"range"`
	Style SheetStyle `json:"style"`
}

type SheetStyleUpdateData struct {
	SpreadsheetToken string `json:"spreadsheetToken,omitempty"`
	UpdatedRange     string `json:"updatedRange,omitempty"`
	UpdatedRows      int    `json:"updatedRows,omitempty"`
	UpdatedColumns   int    `json:"updatedColumns,omitempty"`
	UpdatedCells     int    `json:"updatedCells,omitempty"`
	Revision         int    `json:"revision,omitempty"`
}

type SheetStyleBatchUpdateResponse struct {
	BaseResponse
	Data struct {
		Updates *SheetStyleUpdateData `json:"updates,omitempty"`
	} `json:"data,omitempty"`
}

type OutputSheetStyle struct {
	Success        bool   `json:"success"`
	UpdatedRange   string `json:"updated_range,omitempty"`
	UpdatedRows    int    `json:"updated_rows,omitempty"`
	UpdatedColumns int    `json:"updated_columns,omitempty"`
	UpdatedCells   int    `json:"updated_cells,omitempty"`
	Revision       int    `json:"revision,omitempty"`
}

// --- Sheet Dimension (Resize) Types ---

type SheetDimension struct {
	SheetID        string `json:"sheetId"`
	MajorDimension string `json:"majorDimension"`
	StartIndex     int    `json:"startIndex"`
	EndIndex       int    `json:"endIndex"`
}

type SheetDimensionProperties struct {
	FixedSize int `json:"fixedSize"`
}

type SheetDimensionRangeRequest struct {
	Dimension           SheetDimension           `json:"dimension"`
	DimensionProperties SheetDimensionProperties `json:"dimensionProperties"`
}

type SheetDimensionRangeResponse struct {
	BaseResponse
}

type OutputSheetResize struct {
	Success    bool `json:"success"`
	ColumnsSet int  `json:"columns_set"`
}

// --- Add Sheet Tab Types ---

type AddSheetProperties struct {
	Title string `json:"title"`
	Index int    `json:"index"`
}

type AddSheetRequestItem struct {
	AddSheet struct {
		Properties AddSheetProperties `json:"properties"`
	} `json:"addSheet"`
}

type AddSheetBatchRequest struct {
	Requests []AddSheetRequestItem `json:"requests"`
}

type AddSheetBatchResponse struct {
	BaseResponse
	Data struct {
		Replies []struct {
			AddSheet struct {
				Properties struct {
					SheetID string `json:"sheetId"`
					Title   string `json:"title"`
					Index   int    `json:"index"`
				} `json:"properties"`
			} `json:"addSheet"`
		} `json:"replies"`
	} `json:"data,omitempty"`
}

type OutputSheetAddTab struct {
	Success bool   `json:"success"`
	SheetID string `json:"sheet_id"`
	Title   string `json:"title"`
	Index   int    `json:"index"`
}

// --- Task Types ---

// Task represents a Lark task
type Task struct {
	TaskID         string               `json:"task_id,omitempty"`
	URL            string               `json:"url,omitempty"`
	ParentTaskGUID string               `json:"parent_task_guid,omitempty"`
	Tasklists      []TasklistMembership `json:"tasklists,omitempty"`
	GUID           string               `json:"guid,omitempty"`
	Summary        string               `json:"summary,omitempty"`
	Description    string               `json:"description,omitempty"`
	Due            *TaskDue             `json:"due,omitempty"`
	Creator        *TaskMember          `json:"creator,omitempty"`
	Members        []TaskMember         `json:"members,omitempty"`
	CompletedAt    string               `json:"completed_at,omitempty"`
	CreatedAt      string               `json:"created_at,omitempty"`
	UpdatedAt      string               `json:"updated_at,omitempty"`
	Status         string               `json:"status,omitempty"`
	Mode           int                  `json:"mode,omitempty"`
	Source         int                  `json:"source,omitempty"`
}

// TaskDue represents a task due date
type TaskDue struct {
	Timestamp string `json:"timestamp,omitempty"`
	IsAllDay  bool   `json:"is_all_day,omitempty"`
}

// TaskMember represents a task member (creator, assignee, etc.)
type TaskMember struct {
	ID   string `json:"id,omitempty"`
	Type string `json:"type,omitempty"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// TaskListResponse is the API response for listing tasks
type TaskListResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool   `json:"has_more"`
		PageToken string `json:"page_token,omitempty"`
		Items     []Task `json:"items,omitempty"`
	} `json:"data,omitempty"`
}

// TaskResponse is the API response for getting a single task
type TaskResponse struct {
	BaseResponse
	Data struct {
		Task *Task `json:"task,omitempty"`
	} `json:"data,omitempty"`
}

// --- Task CLI Output Types ---

// OutputTaskList is the list tasks response for CLI
type OutputTaskList struct {
	Tasks   []OutputTask `json:"tasks"`
	Count   int          `json:"count"`
	HasMore bool         `json:"has_more"`
}

// OutputTask is the simplified task format for CLI output
type OutputTask struct {
	TaskID         string               `json:"task_id,omitempty"`
	URL            string               `json:"url,omitempty"`
	ParentTaskGUID string               `json:"parent_task_guid,omitempty"`
	Tasklists      []TasklistMembership `json:"tasklists,omitempty"`
	GUID           string               `json:"guid"`
	Summary        string               `json:"summary"`
	Description    string               `json:"description,omitempty"`
	DueDate        string               `json:"due_date,omitempty"`
	IsAllDay       bool                 `json:"is_all_day,omitempty"`
	Status         string               `json:"status"`
	CreatorID      string               `json:"creator_id,omitempty"`
	CreatorName    string               `json:"creator_name,omitempty"`
	CompletedAt    string               `json:"completed_at,omitempty"`
	CreatedAt      string               `json:"created_at,omitempty"`
}

// --- Drive Upload Types ---

// UploadDriveFileResponse is the API response for uploading a file to Drive
type UploadDriveFileResponse struct {
	BaseResponse
	Data struct {
		FileToken string `json:"file_token"`
	} `json:"data"`
}

// OutputDriveUpload is the CLI output for a drive file upload
type OutputDriveUpload struct {
	FileToken string `json:"file_token"`
	FileName  string `json:"file_name"`
	Size      int64  `json:"size"`
}

// UploadPrepareResponse is the API response for starting a multipart upload
type UploadPrepareResponse struct {
	BaseResponse
	Data struct {
		UploadID  string `json:"upload_id"`
		BlockSize int    `json:"block_size"`
		BlockNum  int    `json:"block_num"`
	} `json:"data"`
}

// UploadFinishResponse is the API response for finishing a multipart upload
type UploadFinishResponse struct {
	BaseResponse
	Data struct {
		FileToken string `json:"file_token"`
	} `json:"data"`
}

// OutputFindMatch is a single match result from doc find
type OutputFindMatch struct {
	BlockID   string `json:"block_id"`
	ParentID  string `json:"parent_id"`
	Index     int    `json:"index"`
	BlockType int    `json:"block_type"`
	Preview   string `json:"preview"`
	// SheetToken and Cell are set for matches inside an embedded sheet block.
	SheetToken string `json:"sheet_token,omitempty"`
	Cell       string `json:"cell,omitempty"`
}

// OutputDocumentFind is the doc find response for CLI
type OutputDocumentFind struct {
	DocumentID string            `json:"document_id"`
	Query      string            `json:"query"`
	Matches    []OutputFindMatch `json:"matches"`
	Count      int               `json:"count"`
}

// OutlineEntry is a single heading entry in the document outline
type OutlineEntry struct {
	BlockID string `json:"block_id"`
	Index   int    `json:"index"`
	Level   int    `json:"level"`
	Text    string `json:"text"`
}

// OutputDocumentOutline is the doc outline response for CLI
type OutputDocumentOutline struct {
	DocumentID string         `json:"document_id"`
	Title      string         `json:"title,omitempty"`
	Outline    []OutlineEntry `json:"outline"`
	Count      int            `json:"count"`
}

// OutputDocumentMove is the doc move response for CLI.
// BlockID is the id of the freshly-inserted block (Lark assigns a new id on
// re-insert, so chaining with --after must use this value, not OldBlockID).
type OutputDocumentMove struct {
	Success            bool            `json:"success"`
	DocumentRevisionID int             `json:"document_revision_id"`
	BlockID            string          `json:"block_id"`
	OldBlockID         string          `json:"old_block_id,omitempty"`
	Blocks             []DocumentBlock `json:"blocks,omitempty"`
}

// OutputDocumentMoveRange is the doc move-range response for CLI.
// NewBlockIDs holds the freshly-assigned block ids in the same order as the
// originally-requested range (start..end).
type OutputDocumentMoveRange struct {
	Success            bool     `json:"success"`
	DocumentRevisionID int      `json:"document_revision_id"`
	Moved              int      `json:"moved"`
	NewBlockIDs        []string `json:"new_block_ids"`
}

// --- Chat Management Types ---

// CreateChatRequest represents a request to create a group chat
type CreateChatRequest struct {
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	UserIDList  []string `json:"user_id_list,omitempty"`
	ChatMode    string   `json:"chat_mode,omitempty"` // group
	ChatType    string   `json:"chat_type,omitempty"` // private, public
	Avatar      string   `json:"avatar,omitempty"`    // image_key uploaded as "avatar"
}

// CreateChatResponse is the API response for chat creation
type CreateChatResponse struct {
	BaseResponse
	Data *struct {
		ChatID string `json:"chat_id"`
	} `json:"data"`
}

// UpdateChatRequest represents a request to update a chat
type UpdateChatRequest struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"` // image_key uploaded as "avatar"
}

// GetChatResponse is the API response for getting chat info
type GetChatResponse struct {
	BaseResponse
	Data *ChatDetail `json:"data"`
}

// ChatDetail contains detailed chat information
type ChatDetail struct {
	ChatID      string `json:"chat_id"`
	Avatar      string `json:"avatar"`
	Name        string `json:"name"`
	Description string `json:"description"`
	OwnerID     string `json:"owner_id"`
	ChatMode    string `json:"chat_mode"`
	ChatType    string `json:"chat_type"`
	External    bool   `json:"external"`
	ChatStatus  string `json:"chat_status"`
	// UserCount / BotCount are returned by GET /im/v1/chats/:chat_id as
	// strings ("2"); FlexInt accepts either a JSON string or number.
	UserCount FlexInt `json:"user_count,omitempty"`
	BotCount  FlexInt `json:"bot_count,omitempty"`
}

// FlexInt decodes an integer that Lark may encode as a JSON number or a
// numeric string. Empty or unparseable values decode to 0.
type FlexInt int

// UnmarshalJSON implements json.Unmarshaler.
func (f *FlexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), "\"")
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		*f = 0
		return nil
	}
	*f = FlexInt(n)
	return nil
}

// ChatMember represents a chat member
type ChatMember struct {
	MemberIDType string `json:"member_id_type,omitempty"`
	MemberID     string `json:"member_id"`
	Name         string `json:"name,omitempty"`
}

// ChatMembersResponse is the API response for listing chat members
type ChatMembersResponse struct {
	BaseResponse
	Data *struct {
		Items     []ChatMember `json:"items"`
		HasMore   bool         `json:"has_more"`
		PageToken string       `json:"page_token"`
	} `json:"data"`
}

// ModifyChatMembersRequest represents a request to add/remove chat members
type ModifyChatMembersRequest struct {
	IDList []string `json:"id_list"`
}

// PinMessageRequest represents a request to pin a message
type PinMessageRequest struct {
	MessageID string `json:"message_id"`
}

// PinMessageResponse is the API response for pinning a message
type PinMessageResponse struct {
	BaseResponse
	Data *struct {
		Pin *PinnedMessage `json:"pin"`
	} `json:"data"`
}

// PinnedMessage represents a pinned message
type PinnedMessage struct {
	MessageID  string `json:"message_id"`
	ChatID     string `json:"chat_id"`
	OperatorID string `json:"operator_id"`
	CreateTime string `json:"create_time"`
}

// ListPinsResponse is the API response for listing pinned messages
type ListPinsResponse struct {
	BaseResponse
	Data *struct {
		Items     []PinnedMessage `json:"items"`
		HasMore   bool            `json:"has_more"`
		PageToken string          `json:"page_token"`
	} `json:"data"`
}

// ChatLinkResponse is the API response for getting a chat link
type ChatLinkResponse struct {
	BaseResponse
	Data *struct {
		ShareLink string `json:"share_link"`
	} `json:"data"`
}

// --- Message Search Types ---

// SearchMessageResult represents a single search hit (schema differs from regular Message)
type SearchMessageResult struct {
	ID          string             `json:"id"`
	DisplayInfo string             `json:"display_info"`
	MetaData    *SearchMessageMeta `json:"meta_data"`
}

// SearchMessageMeta contains metadata for a search result
type SearchMessageMeta struct {
	ChatID         string `json:"chat_id"`
	MessageID      string `json:"message_id"`
	FromID         string `json:"from_id"`
	Type           string `json:"type"` // TEXT, POST, IMAGE, etc.
	IsP2PChat      bool   `json:"is_p2p_chat"`
	CreateTime     string `json:"create_time"`
	UpdateTime     string `json:"update_time"`
	Position       int    `json:"position"`
	ThreadID       string `json:"thread_id,omitempty"`
	ThreadPosition int    `json:"thread_position,omitempty"`
}

// SearchMessagesResponse is the API response for message search
type SearchMessagesResponse struct {
	BaseResponse
	Data *struct {
		Items     []SearchMessageResult `json:"items"`
		HasMore   bool                  `json:"has_more"`
		PageToken string                `json:"page_token"`
	} `json:"data"`
}

// BatchGetMessagesResponse is the API response for batch message fetch
type BatchGetMessagesResponse struct {
	BaseResponse
	Data *struct {
		Items []Message `json:"items"`
	} `json:"data"`
}

// ForwardMessageRequest represents a forward request
type ForwardMessageRequest struct {
	ReceiveID string `json:"receive_id"`
}

// MergeForwardRequest represents a merge-forward request
type MergeForwardRequest struct {
	ReceiveID  string   `json:"receive_id"`
	MessageIDs []string `json:"message_id_list"`
}

// --- Task Write Types ---

// CreateTaskRequest represents a request to create a task
type CreateTaskRequest struct {
	Summary string      `json:"summary"`
	Due     *TaskDue    `json:"due,omitempty"`
	Origin  *TaskOrigin `json:"origin,omitempty"`
}

// TaskOrigin represents the source of a task
type TaskOrigin struct {
	PlatformI18nName map[string]string `json:"platform_i18n_name,omitempty"`
}

// UpdateTaskRequest represents a request to update a task
type UpdateTaskRequest struct {
	Task         map[string]interface{} `json:"task"`
	UpdateFields []string               `json:"update_fields"`
}

// CreateTaskResponse is the API response for task creation/update
type CreateTaskResponse struct {
	BaseResponse
	Data *struct {
		Task *Task `json:"task"`
	} `json:"data"`
}

// TaskCommentRequest represents a request to add a comment
type TaskCommentRequest struct {
	Content      string `json:"content"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
}

// CreateSubtaskRequest represents a request to create a subtask
type CreateSubtaskRequest struct {
	Summary string   `json:"summary"`
	Due     *TaskDue `json:"due,omitempty"`
}

// SubtaskListResponse is the API response for listing subtasks
type SubtaskListResponse struct {
	BaseResponse
	Data *struct {
		Items     []Task `json:"items"`
		HasMore   bool   `json:"has_more"`
		PageToken string `json:"page_token"`
	} `json:"data"`
}

// Tasklist represents a tasklist
type Tasklist struct {
	GUID    string      `json:"guid"`
	Name    string      `json:"name"`
	Creator *TaskMember `json:"creator,omitempty"`
}

// TasklistListResponse is the API response for listing tasklists
type TasklistListResponse struct {
	BaseResponse
	Data *struct {
		Items     []Tasklist `json:"items"`
		HasMore   bool       `json:"has_more"`
		PageToken string     `json:"page_token"`
	} `json:"data"`
}

// CreateTasklistRequest represents a request to create a tasklist
type CreateTasklistRequest struct {
	Name string `json:"name"`
}

// CreateTasklistResponse is the API response for tasklist creation
type CreateTasklistResponse struct {
	BaseResponse
	Data *struct {
		Tasklist *Tasklist `json:"tasklist"`
	} `json:"data"`
}

// AddTaskMemberRequest represents adding members to a task
type AddTaskMemberRequest struct {
	Members []TaskMember `json:"members"`
}

// TaskReminderRequest represents setting a reminder
type TaskReminderRequest struct {
	RelativeFireMinute int `json:"relative_fire_minute"`
}

// --- Bitable Write Types ---

// BitableApp represents a bitable app's metadata
type BitableApp struct {
	AppToken   string `json:"app_token"`
	Name       string `json:"name"`
	Revision   int    `json:"revision,omitempty"`
	IsAdvanced bool   `json:"is_advanced,omitempty"`
	TimeZone   string `json:"time_zone,omitempty"`
}

// CreateBitableRequest creates a new bitable
type CreateBitableRequest struct {
	Name        string `json:"name"`
	FolderToken string `json:"folder_token,omitempty"`
}

// CreateBitableResponse returns the new bitable's metadata
type CreateBitableResponse struct {
	BaseResponse
	Data struct {
		App *BitableApp `json:"app"`
	} `json:"data"`
}

// GetBitableResponse returns bitable metadata
type GetBitableResponse struct {
	BaseResponse
	Data struct {
		App *BitableApp `json:"app"`
	} `json:"data"`
}

// CreateTableRequest creates a new table
type CreateTableRequest struct {
	Table struct {
		Name string `json:"name"`
	} `json:"table"`
}

// CreateTableResponse returns the new table id
type CreateTableResponse struct {
	BaseResponse
	Data struct {
		TableID string `json:"table_id"`
	} `json:"data"`
}

// CreateFieldRequest creates a new field
type CreateFieldRequest struct {
	FieldName string                 `json:"field_name"`
	Type      int                    `json:"type"`
	Property  map[string]interface{} `json:"property,omitempty"`
}

// UpdateFieldRequest updates an existing field
type UpdateFieldRequest struct {
	FieldName string                 `json:"field_name,omitempty"`
	Type      int                    `json:"type,omitempty"`
	Property  map[string]interface{} `json:"property,omitempty"`
}

// CreateFieldResponse wraps the created field
type CreateFieldResponse struct {
	BaseResponse
	Data struct {
		Field *BitableField `json:"field"`
	} `json:"data"`
}

// CreateRecordRequest creates a single record
type CreateRecordRequest struct {
	Fields map[string]interface{} `json:"fields"`
}

// CreateRecordResponse wraps the created record
type CreateRecordResponse struct {
	BaseResponse
	Data struct {
		Record *BitableRecord `json:"record"`
	} `json:"data"`
}

// UpdateRecordRequest updates a record
type UpdateRecordRequest struct {
	Fields map[string]interface{} `json:"fields"`
}

// BatchCreateRecordsRequest batch-creates records
type BatchCreateRecordsRequest struct {
	Records []CreateRecordRequest `json:"records"`
}

// BatchCreateRecordsResponse wraps created records
type BatchCreateRecordsResponse struct {
	BaseResponse
	Data struct {
		Records []BitableRecord `json:"records"`
	} `json:"data"`
}

// BatchDeleteRecordsRequest batch-deletes records by id
type BatchDeleteRecordsRequest struct {
	Records []string `json:"records"`
}

// SearchRecordsRequest searches records with filter/sort
type SearchRecordsRequest struct {
	ViewID     string                   `json:"view_id,omitempty"`
	FieldNames []string                 `json:"field_names,omitempty"`
	Sort       []map[string]interface{} `json:"sort,omitempty"`
	Filter     map[string]interface{}   `json:"filter,omitempty"`
	Automatic  bool                     `json:"automatic_fields,omitempty"`
}

// SearchRecordsResponse wraps search results
type SearchRecordsResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool            `json:"has_more"`
		PageToken string          `json:"page_token,omitempty"`
		Total     int             `json:"total,omitempty"`
		Items     []BitableRecord `json:"items,omitempty"`
	} `json:"data"`
}

// --- Wiki Write Types ---

// WikiSpace represents a wiki space.
type WikiSpace struct {
	SpaceID     string `json:"space_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	SpaceType   string `json:"space_type,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
	OpenSharing string `json:"open_sharing,omitempty"`
}

// WikiSpacesResponse wraps a list of wiki spaces.
type WikiSpacesResponse struct {
	BaseResponse
	Data struct {
		HasMore   bool        `json:"has_more"`
		PageToken string      `json:"page_token,omitempty"`
		Items     []WikiSpace `json:"items,omitempty"`
	} `json:"data"`
}

// WikiSpaceResponse wraps a single wiki space.
type WikiSpaceResponse struct {
	BaseResponse
	Data struct {
		Space *WikiSpace `json:"space"`
	} `json:"data"`
}

// CreateWikiNodeRequest creates a wiki node.
type CreateWikiNodeRequest struct {
	ObjType         string `json:"obj_type"` // doc, docx, sheet, bitable, mindnote, file, slides
	ParentNodeToken string `json:"parent_node_token,omitempty"`
	NodeType        string `json:"node_type,omitempty"` // origin (default) or shortcut
	OriginNodeToken string `json:"origin_node_token,omitempty"`
	Title           string `json:"title,omitempty"`
}

// CreateWikiNodeResponse wraps the created wiki node.
type CreateWikiNodeResponse struct {
	BaseResponse
	Data struct {
		Node *WikiNode `json:"node"`
	} `json:"data"`
}

// MoveWikiNodeRequest moves a wiki node under a new parent.
type MoveWikiNodeRequest struct {
	TargetParentToken string `json:"target_parent_token,omitempty"`
	TargetSpaceID     string `json:"target_space_id,omitempty"`
}

// MoveWikiNodeResponse wraps the moved wiki node.
type MoveWikiNodeResponse struct {
	BaseResponse
	Data struct {
		Node *WikiNode `json:"node"`
	} `json:"data"`
}

// --- Meetings (VC) Types ---

// Meeting represents a video conferencing meeting.
type Meeting struct {
	ID             string              `json:"id"`
	Topic          string              `json:"topic,omitempty"`
	URL            string              `json:"url,omitempty"`
	MeetingNo      string              `json:"meeting_no,omitempty"`
	StartTime      string              `json:"start_time,omitempty"`
	EndTime        string              `json:"end_time,omitempty"`
	HostUser       *MeetingParticipant `json:"host_user,omitempty"`
	Status         string              `json:"status,omitempty"`
	ParticipantCnt int                 `json:"participant_count,omitempty"`
	Type           string              `json:"type,omitempty"`
	OwnerID        string              `json:"owner_id,omitempty"`
	CreateTime     string              `json:"create_time,omitempty"`
}

// MeetingParticipant represents a meeting participant.
type MeetingParticipant struct {
	ID     string `json:"id,omitempty"`
	UserID string `json:"user_id,omitempty"`
	Role   string `json:"role,omitempty"`
}

// MeetingNotes represents meeting notes content.
type MeetingNotes struct {
	MeetingID string `json:"meeting_id"`
	Doc       string `json:"doc_token,omitempty"`
	Content   string `json:"content,omitempty"`
	URL       string `json:"url,omitempty"`
}

// MeetingRecording represents a meeting recording.
type MeetingRecording struct {
	MeetingID   string `json:"meeting_id"`
	URL         string `json:"url,omitempty"`
	Duration    int    `json:"duration,omitempty"`
	MinuteToken string `json:"minute_token,omitempty"`
}

// SearchMeetingsOptions filter options for SearchMeetings.
type SearchMeetingsOptions struct {
	StartTime     string // Unix seconds
	EndTime       string // Unix seconds
	MeetingNo     string
	OrganizerID   string
	ParticipantID string
	PageSize      int
	PageToken     string
}

// MeetingListResponse wraps a list of meetings.
type MeetingListResponse struct {
	BaseResponse
	Data struct {
		HasMore     bool      `json:"has_more"`
		PageToken   string    `json:"page_token,omitempty"`
		Items       []Meeting `json:"meeting_list,omitempty"`
		MeetingList []Meeting `json:"items,omitempty"`
	} `json:"data"`
}

// MeetingResponse wraps a single meeting.
type MeetingResponse struct {
	BaseResponse
	Data struct {
		Meeting *Meeting `json:"meeting"`
	} `json:"data"`
}

// MeetingNotesResponse wraps meeting notes.
type MeetingNotesResponse struct {
	BaseResponse
	Data *MeetingNotes `json:"data"`
}

// MeetingRecordingResponse wraps meeting recording info.
type MeetingRecordingResponse struct {
	BaseResponse
	Data struct {
		Recording *MeetingRecording `json:"recording"`
	} `json:"data"`
}
