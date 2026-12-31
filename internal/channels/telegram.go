// Package channels contains optional transport adapters. It owns no Agent,
// task, permission, persistence or execution state.
package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/endview/freeagent/internal/channelwire"
)

const telegramBodyLimit = 1 << 20

type TelegramAPI struct {
	base  string
	token string
	http  *http.Client
}

// TelegramError never formats the token-bearing request URL or the upstream
// description. Sending uncertainty is delivery uncertainty, not a reason to
// repeat the model or its tool execution.
type TelegramError struct {
	Formatting bool
	Status     int
	RetryAfter time.Duration
	Uncertain  bool
}

func (e *TelegramError) DispatchCertain() bool     { return !e.Uncertain }
func (e *TelegramError) RetryDelay() time.Duration { return e.RetryAfter }

func (e *TelegramError) Error() string {
	return fmt.Sprintf("telegram: API failure status=%d delivery_unknown=%t", e.Status, e.Uncertain)
}

func NewTelegramAPI(base, token string, client *http.Client) (*TelegramAPI, error) {
	if base == "" {
		base = "https://api.telegram.org"
	}
	u, err := url.Parse(base)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, errors.New("telegram: invalid API origin")
	}
	local := net.ParseIP(u.Hostname())
	if !(u.Scheme == "https" && u.Host == "api.telegram.org" || u.Scheme == "http" && local != nil && local.IsLoopback()) {
		return nil, errors.New("telegram: official HTTPS origin or an explicit loopback fixture is required")
	}
	if len(token) < 8 || len(token) > 256 {
		return nil, errors.New("telegram: invalid token")
	}
	for _, r := range token {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ':' || r == '_' || r == '-') {
			return nil, errors.New("telegram: invalid token")
		}
	}
	var copy http.Client
	if client != nil {
		copy = *client
	}
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	copy.Timeout = 65 * time.Second
	return &TelegramAPI{base: strings.TrimRight(base, "/"), token: token, http: &copy}, nil
}

func (api *TelegramAPI) call(ctx context.Context, method string, input, result any, delivery bool) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return errors.New("telegram: invalid request")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, api.base+"/bot"+api.token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return &TelegramError{Uncertain: false}
	}
	request.Header.Set("Content-Type", "application/json")
	if ctx.Err() != nil {
		return &TelegramError{Uncertain: false}
	}
	response, err := api.http.Do(request)
	if err != nil {
		return &TelegramError{Uncertain: delivery}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, telegramBodyLimit+1))
	if err != nil || len(body) > telegramBodyLimit {
		return &TelegramError{Status: response.StatusCode, Uncertain: delivery}
	}
	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return &TelegramError{Status: response.StatusCode, Uncertain: delivery}
	}
	if !envelope.OK || response.StatusCode != http.StatusOK {
		status := response.StatusCode
		if envelope.ErrorCode != 0 {
			status = envelope.ErrorCode
		}
		description := strings.ToLower(envelope.Description)
		formatting := status == 400 && (strings.Contains(description, "can't parse entities") || strings.Contains(description, "entity offset") || strings.Contains(description, "entity length"))
		uncertain := delivery && (status >= 500 || response.StatusCode >= 500)
		return &TelegramError{Status: status, Formatting: formatting && !uncertain, RetryAfter: telegramRetryDelay(status, envelope.Parameters.RetryAfter), Uncertain: uncertain}
	}
	if result != nil && json.Unmarshal(envelope.Result, result) != nil {
		return &TelegramError{Status: response.StatusCode, Uncertain: delivery}
	}
	return nil
}

func telegramRetryDelay(status int, seconds int64) time.Duration {
	if status != 429 || seconds <= 0 || seconds > (1<<63-1)/int64(time.Second) {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

type TelegramUser struct {
	ID                   int64  `json:"id"`
	IsBot                bool   `json:"is_bot"`
	Username             string `json:"username"`
	FirstName            string `json:"first_name"`
	LastName             string `json:"last_name"`
	CanReadGroupMessages bool   `json:"can_read_all_group_messages"`
}
type TelegramChat struct {
	ID          int64                `json:"id"`
	Type        string               `json:"type"`
	Title       string               `json:"title"`
	Forum       bool                 `json:"is_forum"`
	Permissions *TelegramPermissions `json:"permissions"`
}

type TelegramPermissions struct {
	CanSend bool `json:"can_send_messages"`
}

func (api *TelegramAPI) GroupCanSend(ctx context.Context, chat int64) (bool, error) {
	var result TelegramChat
	if err := api.call(ctx, "getChat", map[string]int64{"chat_id": chat}, &result, false); err != nil {
		return false, err
	}
	if result.ID != chat || result.Permissions == nil {
		return false, errors.New("telegram: current group permissions unavailable")
	}
	return result.Permissions.CanSend, nil
}

type TelegramEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}
type TelegramMessage struct {
	ThreadID        int64             `json:"message_thread_id"`
	Topic           bool              `json:"is_topic_message"`
	MigrateTo       int64             `json:"migrate_to_chat_id"`
	MigrateFrom     int64             `json:"migrate_from_chat_id"`
	Sticker         *TelegramSticker  `json:"sticker"`
	Document        *TelegramDocument `json:"document"`
	Voice           *TelegramDocument `json:"voice"`
	Photo           []TelegramPhoto   `json:"photo"`
	Caption         string            `json:"caption"`
	CaptionEntities []TelegramEntity  `json:"caption_entities"`
	ID              int64             `json:"message_id"`
	Date            int64             `json:"date"`
	Chat            TelegramChat      `json:"chat"`
	From            *TelegramUser     `json:"from"`
	SenderChat      *TelegramChat     `json:"sender_chat"`
	Text            string            `json:"text"`
	Entities        []TelegramEntity  `json:"entities"`
	ReplyTo         *TelegramMessage  `json:"reply_to_message"`
}
type TelegramCallback struct {
	ID      string           `json:"id"`
	From    TelegramUser     `json:"from"`
	Message *TelegramMessage `json:"message"`
	Data    string           `json:"data"`
}
type TelegramUpdate struct {
	MyMember      *TelegramMemberUpdate  `json:"my_chat_member"`
	ReactionCount *TelegramReactionCount `json:"message_reaction_count"`
	Reaction      *TelegramReaction      `json:"message_reaction"`
	ID            int64                  `json:"update_id"`
	Message       *TelegramMessage       `json:"message"`
	Callback      *TelegramCallback      `json:"callback_query"`
}

type TelegramMember struct {
	Status  string `json:"status"`
	CanSend bool   `json:"can_send_messages"`
	Member  bool   `json:"is_member"`
}
type TelegramMemberUpdate struct {
	Chat TelegramChat   `json:"chat"`
	Date int64          `json:"date"`
	New  TelegramMember `json:"new_chat_member"`
}
type TelegramButton struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}
type TelegramKeyboard struct {
	Rows [][]TelegramButton `json:"inline_keyboard"`
}

func (api *TelegramAPI) Me(ctx context.Context) (TelegramUser, error) {
	var user TelegramUser
	err := api.call(ctx, "getMe", struct{}{}, &user, false)
	if err == nil && (user.ID <= 0 || !user.IsBot || user.Username == "") {
		err = errors.New("telegram: incomplete bot identity")
	}
	return user, err
}

func (api *TelegramAPI) DropPendingUpdates(ctx context.Context) error {
	var ok bool
	if err := api.call(ctx, "deleteWebhook", map[string]bool{"drop_pending_updates": true}, &ok, true); err != nil {
		return err
	}
	if !ok {
		return errors.New("telegram: cutover purge was not confirmed")
	}
	return nil
}
func (api *TelegramAPI) Poll(ctx context.Context, offset int64, waitSeconds int) ([]TelegramUpdate, error) {
	if waitSeconds < 0 || waitSeconds > 50 {
		return nil, errors.New("telegram: invalid long-poll timeout")
	}
	var updates []TelegramUpdate
	err := api.call(ctx, "getUpdates", struct {
		Offset  int64    `json:"offset"`
		Limit   int      `json:"limit"`
		Timeout int      `json:"timeout"`
		Allowed []string `json:"allowed_updates"`
	}{offset, 100, waitSeconds, []string{"message", "callback_query", "message_reaction", "message_reaction_count", "my_chat_member"}}, &updates, false)
	if err == nil && len(updates) > 100 {
		return nil, errors.New("telegram: update batch exceeds bound")
	}
	return updates, err
}
func validTelegramText(text string, maxUnits int) bool {
	if !utf8.ValidString(text) {
		return false
	}
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
	}
	return units > 0 && units <= maxUnits
}
func validateKeyboard(keyboard *TelegramKeyboard) error {
	if keyboard == nil {
		return nil
	}
	if len(keyboard.Rows) > 8 {
		return errors.New("telegram: keyboard exceeds bound")
	}
	for _, row := range keyboard.Rows {
		if len(row) > 8 {
			return errors.New("telegram: keyboard row exceeds bound")
		}
		for _, b := range row {
			if !validTelegramText(b.Text, 64) || len(b.Data) < 1 || len(b.Data) > 64 {
				return errors.New("telegram: invalid callback button")
			}
		}
	}
	return nil
}
func (api *TelegramAPI) Send(ctx context.Context, chatID, replyTo int64, text string, keyboard *TelegramKeyboard) (int64, error) {
	return api.send(ctx, chatID, replyTo, text, nil, keyboard)
}

// SendFormatted only retries a confirmed formatting rejection, with the same
// visible text. Unknown delivery, invalid destinations and forbidden sends
// never trigger a second platform request.
func (api *TelegramAPI) SendFormatted(ctx context.Context, chatID, replyTo int64, text string, entities []channelwire.TextEntity, keyboard *TelegramKeyboard, thread ...string) (int64, bool, error) {
	if err := validateTelegramEntities(text, entities); err != nil {
		return 0, false, err
	}
	id, err := api.send(ctx, chatID, replyTo, text, entities, keyboard, thread...)
	var upstream *TelegramError
	if len(entities) > 0 && errors.As(err, &upstream) && upstream.Formatting && !upstream.Uncertain {
		id, err = api.send(ctx, chatID, replyTo, text, nil, keyboard, thread...)
		return id, true, err
	}
	return id, false, err
}

func (api *TelegramAPI) send(ctx context.Context, chatID, replyTo int64, text string, entities []channelwire.TextEntity, keyboard *TelegramKeyboard, thread ...string) (int64, error) {
	if chatID == 0 || !validTelegramText(text, 4096) {
		return 0, errors.New("telegram: invalid text or target")
	}
	if err := validateKeyboard(keyboard); err != nil {
		return 0, err
	}
	input := map[string]any{"chat_id": chatID, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}
	if err := telegramThread(input, thread); err != nil {
		return 0, err
	}
	if len(entities) != 0 {
		input["entities"] = entities
	}
	if replyTo > 0 {
		input["reply_parameters"] = map[string]any{"message_id": replyTo}
	}
	if keyboard != nil {
		input["reply_markup"] = keyboard
	}
	var result TelegramMessage
	err := api.call(ctx, "sendMessage", input, &result, true)
	if err == nil && (result.ID <= 0 || result.Chat.ID != chatID) {
		err = &TelegramError{Status: http.StatusOK, Uncertain: true}
	}
	return result.ID, err
}
func (api *TelegramAPI) Edit(ctx context.Context, chatID, messageID int64, text string, keyboard *TelegramKeyboard) error {
	return api.EditFormatted(ctx, chatID, messageID, text, nil, keyboard)
}
func (api *TelegramAPI) EditFormatted(ctx context.Context, chatID, messageID int64, text string, entities []channelwire.TextEntity, keyboard *TelegramKeyboard) error {
	if chatID == 0 || messageID <= 0 || !validTelegramText(text, 4096) {
		return errors.New("telegram: invalid edit")
	}
	if err := validateKeyboard(keyboard); err != nil {
		return err
	}
	if err := validateTelegramEntities(text, entities); err != nil {
		return err
	}
	input := map[string]any{"chat_id": chatID, "message_id": messageID, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}
	if len(entities) > 0 {
		input["entities"] = entities
	}
	if keyboard != nil {
		input["reply_markup"] = keyboard
	}
	return api.call(ctx, "editMessageText", input, nil, true)
}
func (api *TelegramAPI) AnswerCallback(ctx context.Context, id, text string) error {
	if id == "" || len(id) > 256 || len(text) > 800 {
		return errors.New("telegram: invalid callback answer")
	}
	return api.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil, true)
}

// SplitTelegramText is bounded by UTF-16 units so non-BMP text never exceeds
// the platform bound. It performs no Markdown/HTML interpretation.
func SplitTelegramText(text string) []string {
	var result []string
	for _, part := range channelwire.SplitTextParts(channelwire.TextPart{Text: text}, 4000) {
		result = append(result, part.Text)
	}
	return result
}

func (api *TelegramAPI) ChatAction(ctx context.Context, chatID int64, action string, thread ...string) error {
	if chatID == 0 || action != "typing" && action != "upload_document" && action != "choose_sticker" {
		return errors.New("telegram: invalid activity")
	}
	var ok bool
	input := map[string]any{"chat_id": chatID, "action": action}
	if err := telegramThread(input, thread); err != nil {
		return err
	}
	if err := api.call(ctx, "sendChatAction", input, &ok, false); err != nil {
		return err
	}
	if !ok {
		return &TelegramError{Status: 200}
	}
	return nil
}

func validateTelegramEntities(text string, entities []channelwire.TextEntity) error {
	if len(entities) > 1024 {
		return errors.New("telegram: too many text entities")
	}
	boundaries := map[int]bool{0: true}
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
		boundaries[units] = true
	}
	for _, entity := range entities {
		if entity.Offset < 0 || entity.Length <= 0 || entity.Offset > units || entity.Length > units-entity.Offset || !boundaries[entity.Offset] || !boundaries[entity.Offset+entity.Length] {
			return errors.New("telegram: invalid UTF-16 entity range")
		}
		switch entity.Type {
		case "bold", "italic", "strikethrough", "code", "pre", "blockquote":
		case "text_link":
			if telegramSafeURL(entity.URL) == "" {
				return errors.New("telegram: invalid link entity")
			}
		default:
			return errors.New("telegram: unsupported text entity")
		}
		if len(entity.Language) > 64 || strings.ContainsAny(entity.Language, "\x00\r\n") {
			return errors.New("telegram: invalid code language")
		}
	}
	return nil
}

type TelegramDocument struct {
	ID    string `json:"file_id"`
	Name  string `json:"file_name"`
	Bytes int64  `json:"file_size"`
}
type TelegramPhoto struct {
	ID    string `json:"file_id"`
	Bytes int64  `json:"file_size"`
}

type TelegramEvent struct {
	ThreadID      string
	Lifecycle     *channelwire.Lifecycle
	Sticker       *channelwire.Sticker
	Reaction      *channelwire.Reaction
	Media         []MediaRef
	ReplyTo       string
	UpdateID      int64
	ApplicationID string
	ChatID        int64
	ChatKind      string
	PersonID      string
	DisplayName   string
	MessageID     int64
	Text          string
	Triggered     bool
	Date          int64
	CallbackID    string
	CallbackData  string
}

func TelegramEventFromUpdate(update TelegramUpdate, bot TelegramUser) (TelegramEvent, bool) {
	event := TelegramEvent{UpdateID: update.ID, ApplicationID: strconv.FormatInt(bot.ID, 10)}
	if bot.ID <= 0 || !bot.IsBot || bot.Username == "" {
		return event, false
	}
	if member := update.MyMember; member != nil {
		if member.Chat.ID == 0 || member.Chat.Type != "group" && member.Chat.Type != "supergroup" {
			return event, false
		}
		state := member.New
		canSend := state.Status == "administrator" || state.Status == "creator" || state.Status == "member" || state.Status == "restricted" && state.Member && state.CanSend
		event.ChatID, event.ChatKind, event.Date = member.Chat.ID, member.Chat.Type, member.Date
		event.Lifecycle = &channelwire.Lifecycle{Kind: "membership", Status: state.Status, CanSend: canSend, Forum: member.Chat.Forum}
		return event, true
	}
	if m := update.Message; m != nil && (m.MigrateTo != 0 || m.MigrateFrom != 0) {
		oldID, newID := m.Chat.ID, m.MigrateTo
		if m.MigrateFrom != 0 {
			oldID, newID = m.MigrateFrom, m.Chat.ID
		}
		if oldID >= 0 || newID >= 0 || oldID == newID {
			return event, false
		}
		event.ChatID, event.Date, event.ChatKind = oldID, m.Date, "group"
		event.Lifecycle = &channelwire.Lifecycle{Kind: "migration", NewChatID: strconv.FormatInt(newID, 10)}
		return event, true
	}
	if update.Reaction != nil {
		return telegramReactionEvent(update, bot)
	}
	if update.ReactionCount != nil {
		return telegramReactionCountEvent(update, bot)
	}
	if update.Callback != nil {
		c := update.Callback
		if c.Message == nil || c.Message.Date == 0 || c.Message.Chat.ID == 0 || c.From.ID <= 0 || c.From.IsBot || len(c.Data) > 64 {
			return event, false
		}
		if c.Message.Chat.Type != "private" && c.Message.Chat.Type != "group" && c.Message.Chat.Type != "supergroup" {
			return event, false
		}
		event.ChatID, event.ChatKind, event.MessageID = c.Message.Chat.ID, c.Message.Chat.Type, c.Message.ID
		event.ThreadID = telegramTopic(c.Message)
		event.PersonID = "telegram:user:" + strconv.FormatInt(c.From.ID, 10)
		event.CallbackID, event.CallbackData = c.ID, c.Data
		event.Date = c.Message.Date
		return event, true
	}
	m := update.Message
	if m != nil && m.Sticker != nil {
		sticker, err := m.Sticker.Wire()
		if err != nil {
			return event, false
		}
		event.Sticker = &sticker
		copy := *m
		copy.Text = "[收到贴纸；类型=" + sticker.Format + "，emoji=" + sticker.Emoji + "，集合=" + sticker.SetName + "]"
		if sticker.Format == "webp" {
			event.Media = []MediaRef{{ID: sticker.FileID, Name: "sticker.png", Bytes: sticker.Bytes, Image: true, PreviewFormat: "webp"}}
		} else if sticker.Thumbnail != nil {
			event.Media = []MediaRef{*sticker.Thumbnail}
			copy.Text += " [仅预览帧，不含动画过程]"
		} else {
			copy.Text += " [没有可用预览；只能读取元信息]"
		}
		m = &copy
	}
	if m != nil && m.Voice != nil && m.Chat.Type == "private" {
		voice := *m.Voice
		voice.Name = "voice.ogg"
		clone := *m
		clone.Text = "/voice"
		clone.Document = &voice
		m = &clone
	}
	if m != nil && (m.Document != nil || len(m.Photo) > 0) {
		copy := *m
		if copy.Text == "" {
			copy.Text = copy.Caption
			copy.Entities = copy.CaptionEntities
		}
		if copy.Text == "" {
			copy.Text = "[附件]"
		}
		m = &copy
		if m.Document != nil {
			event.Media = []MediaRef{{ID: m.Document.ID, Name: m.Document.Name, Bytes: m.Document.Bytes}}
		} else {
			photo := m.Photo[len(m.Photo)-1]
			event.Media = []MediaRef{{ID: photo.ID, Name: "photo.jpg", Bytes: photo.Bytes, Image: true}}
		}
	}
	if m == nil || m.Chat.ID == 0 || m.ID <= 0 || m.Text == "" || len(m.Text) > 32<<10 {
		return event, false
	}
	if m.Chat.Type != "private" && m.Chat.Type != "group" && m.Chat.Type != "supergroup" {
		return event, false
	}
	if m.From != nil && m.From.IsBot && m.SenderChat == nil {
		return event, false
	}
	event.ChatID, event.ChatKind, event.MessageID, event.Text, event.Date = m.Chat.ID, m.Chat.Type, m.ID, m.Text, m.Date
	event.ThreadID = telegramTopic(m)
	if m.From != nil && m.From.ID > 0 && m.SenderChat == nil {
		event.PersonID = "telegram:user:" + strconv.FormatInt(m.From.ID, 10)
		event.DisplayName = strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
	}
	if m.ReplyTo != nil {
		event.ReplyTo = strconv.FormatInt(m.ReplyTo.ID, 10)
	}
	event.Triggered = m.Chat.Type == "private"
	if m.ReplyTo != nil && m.ReplyTo.From != nil && m.ReplyTo.From.ID == bot.ID {
		event.Triggered = true
	}
	units := utf16.Encode([]rune(m.Text))
	for _, entity := range m.Entities {
		if entity.Offset < 0 || entity.Length < 1 || entity.Offset > len(units) || entity.Length > len(units)-entity.Offset {
			continue
		}
		value := string(utf16.Decode(units[entity.Offset : entity.Offset+entity.Length]))
		if entity.Type == "mention" && strings.EqualFold(value, "@"+bot.Username) {
			event.Triggered = true
		}
		if entity.Type == "bot_command" && entity.Offset == 0 {
			parts := strings.SplitN(value, "@", 2)
			if len(parts) == 1 || strings.EqualFold(parts[1], bot.Username) {
				event.Triggered = true
			}
		}
	}
	return event, true
}
