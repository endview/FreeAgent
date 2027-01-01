package chatui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/endview/freeagent/internal/buildinfo"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/publicweb"
)

type Stream struct {
	Attempt     string `json:"attempt"`
	Run         string `json:"run"`
	Raw         string `json:"raw"`
	Interrupted bool   `json:"interrupted"`
	Truncated   bool   `json:"truncated,omitempty"`
}

// Server owns only transport state; TaskService owns execution and persistence.
type Server struct {
	wxScan          weixinScan
	queueSignal     chan struct{}
	queueDone       chan struct{}
	queueMu         sync.Mutex
	queueWaiting    atomic.Bool
	hostManagement  *instancehost.Manager
	clients         map[string]time.Time
	clientRequests  int
	idleOnce        sync.Once
	public          *PublicServer
	webLogin        *PublicServer
	webDisabled     bool
	attachmentSlots chan struct{}
	tasks           *harness.TaskService
	origin          string
	host            string
	token           string
	attachToken     string
	ctx             context.Context
	cancel          context.CancelFunc
	mu              sync.Mutex
	running         map[string]*ownerExecution
	deliveries      []func(context.Context, harness.RunResult) error
	stopping        bool
	closed          bool
	streams         map[string]Stream
	listeners       map[chan []byte]bool
	generation      string
	eventSeq        uint64
	stateSeq        uint64 // excludes transient model text, which streams snapshot in memory
	eventLog        []harness.Event
	wg              sync.WaitGroup
	stopRequested   chan struct{}
	stopOnce        sync.Once
	ownerInfo       handoff.EngineInfo
	channelBridge   *harness.ChannelBridge
	channelChange   sync.Mutex
	channelConfig   harness.ChannelsConfig
}

func NewToken() string {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw[:])
}

func NewServer(ctx context.Context, tasks *harness.TaskService, origin, token string) (*Server, error) {
	return newServer(ctx, tasks, origin, token, token)
}

func NewServerWithAttach(ctx context.Context, tasks *harness.TaskService, origin, token, attachToken string) (*Server, error) {
	return newServer(ctx, tasks, origin, token, attachToken)
}

func newServer(ctx context.Context, tasks *harness.TaskService, origin, token, attachToken string) (*Server, error) {
	address, err := url.Parse(origin)
	if err != nil || address.Scheme != "http" || address.Path != "" || address.RawQuery != "" ||
		address.User != nil || address.Fragment != "" || len(token) < 32 || len(attachToken) < 32 || ctx == nil || tasks == nil {
		return nil, errors.New("chat: explicit loopback origin, token, tasks and context are required")
	}
	ip := net.ParseIP(address.Hostname())
	if ip == nil || !ip.IsLoopback() || address.Port() == "" {
		return nil, errors.New("chat: only numeric loopback listeners are supported")
	}
	lifetime, cancel := context.WithCancel(ctx)
	server := &Server{attachmentSlots: make(chan struct{}, 4), tasks: tasks, origin: origin, host: address.Host, token: token, attachToken: attachToken,
		ctx: lifetime, cancel: cancel, streams: map[string]Stream{}, listeners: map[chan []byte]bool{},
		stopRequested: make(chan struct{}), running: make(map[string]*ownerExecution)}
	server.generation = NewToken()
	data := tasks.DataDir()
	tasks.SetAdministratorGuard(func() (harness.AdministratorEpoch, func(), error) {
		id, epoch, release, err := publicweb.LockAdministrator(data)
		return harness.AdministratorEpoch{AccountID: id, Epoch: epoch}, release, err
	})
	tasks.SetCommandGeneration(server.generation)
	tasks.SetApproval(nil)
	tasks.SetEvents(server.onEvent)
	server.queueSignal = make(chan struct{}, 1)
	tasks.SetScheduledGenerationOwner(lifetime, server.DispatchChannel, server.wakeQueues)
	server.queueDone = make(chan struct{})
	go server.queueLoop()
	go server.watchDatabaseOwner()
	return server, nil
}

func (server *Server) SetGeneration(generation string) {
	if strings.TrimSpace(generation) == "" {
		return
	}
	server.mu.Lock()
	server.generation = generation
	server.tasks.SetCommandGeneration(generation)
	server.eventSeq = 0
	server.stateSeq = 0
	server.eventLog = nil
	server.mu.Unlock()
}

// SetOwnerInfo adds discovery metadata to attach state without exposing either
// capability secret. It is intentionally kept as transport state; the owner
// lock and persisted Harness records remain authoritative.
func (server *Server) SetOwnerInfo(info handoff.EngineInfo) {
	server.mu.Lock()
	server.ownerInfo = info
	server.mu.Unlock()
}

// StopRequested is closed when an attached client has requested a graceful
// owner handoff. The process that owns the Store performs final shutdown and
// releases owner.lock.
func (server *Server) StopRequested() <-chan struct{} { return server.stopRequested }

func (server *Server) requestStopLocked() {
	server.stopOnce.Do(func() { close(server.stopRequested) })
}

func (server *Server) Close() {
	server.mu.Lock()
	server.closed = true
	for _, execution := range server.running {
		execution.cancel()
	}
	server.mu.Unlock()
	server.cancel()
	server.tasks.Cancel()
	if server.queueDone != nil {
		<-server.queueDone
	}
	server.wg.Wait()
	_ = server.tasks.CloseCommands("owner_shutdown")
	if server.channelBridge != nil {
		_ = server.channelBridge.Close()
	}
}

func (server *Server) onEvent(event harness.Event) {
	if event.Kind == harness.EventInputChanged {
		server.wakeQueues()
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	server.eventSeq++
	if event.Kind != harness.EventModelText {
		server.stateSeq = server.eventSeq
	}
	event.Seq = server.eventSeq
	event.Generation = server.generation
	server.eventLog = append(server.eventLog, event)
	if len(server.eventLog) > 256 {
		server.eventLog = server.eventLog[len(server.eventLog)-256:]
	}
	if event.Purpose == "" && event.AttemptID != "" {
		key := event.AttemptID
		stream := server.streams[key]
		switch event.Kind {
		case "model_started":
			// Preserve streams from other foreground conversations.
			for id, old := range server.streams {
				if old.Run == event.RunID {
					delete(server.streams, id)
				}
			}
			if len(server.streams) >= 16 {
				for id, old := range server.streams {
					if old.Interrupted {
						delete(server.streams, id)
					}
				}
			}
			server.streams[key] = Stream{Attempt: key, Run: event.RunID}
		case "model_text":
			if len(stream.Raw)+len(event.Message) <= 1<<20 {
				stream.Raw += event.Message
			} else {
				stream.Truncated = true
			}
			server.streams[key] = stream
		case "model_finished":
			delete(server.streams, key)
		case "model_interrupted":
			stream.Interrupted = true
			server.streams[key] = stream
		}
	}
	if len(event.Message) > 64<<10 {
		event.Message, event.Kind = "", harness.EventRefresh
	}
	raw, _ := json.Marshal(event)
	server.broadcastLocked(raw)
}

func (server *Server) broadcastLocked(raw []byte) {
	for listener := range server.listeners {
		select {
		case listener <- raw:
		default:
			// Backpressure closes this stream. Reconnect reads a snapshot.
			close(listener)
			delete(server.listeners, listener)
		}
	}
}

func (server *Server) notify(kind, chat, message string) {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.eventSeq++
	server.stateSeq = server.eventSeq
	event := harness.Event{Seq: server.eventSeq, Generation: server.generation, Kind: kind, ConversationID: chat, Message: message}
	server.eventLog = append(server.eventLog, event)
	if len(server.eventLog) > 256 {
		server.eventLog = server.eventLog[len(server.eventLog)-256:]
	}
	raw, _ := json.Marshal(event)
	server.broadcastLocked(raw)
}

func (server *Server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	header := writer.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: blob:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	_, public := publicRequestFrom(request.Context())
	if !public {
		header.Set("X-FreeAgent-Core", server.tasks.CoreID())
	}
	if !public && (!validLocalHost(request.Host) || request.Header.Get("Origin") != "" && request.Header.Get("Origin") != "http://"+request.Host ||
		request.Header.Get("Sec-Fetch-Site") == "cross-site") {
		server.writeError(writer, http.StatusForbidden, "origin", "请从本地 Chat 地址打开页面。")
		return
	}
	path := request.URL.Path
	if !public && server.browserRequest(writer, request) {
		return
	}
	if !strings.HasPrefix(path, "/api/") {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(path, "/assets/") {
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.FileServerFS(Assets()).ServeHTTP(writer, request)
		return
	}
	if server.channelPluginAPI(writer, request) {
		return
	}
	key := request.Header.Get("X-FreeAgent-Key")
	attachKey := request.Header.Get("X-FreeAgent-Attach")
	keyOK := public || subtle.ConstantTimeCompare([]byte(key), []byte(server.token)) == 1
	attachOK := subtle.ConstantTimeCompare([]byte(attachKey), []byte(server.attachToken)) == 1
	if !keyOK && !attachOK {
		server.writeError(writer, http.StatusUnauthorized, "auth", "需要本次启动的 Chat 地址。")
		return
	}
	leave, admitted := server.enterClientRequest(request)
	if !admitted {
		server.writeError(writer, 503, "owner_stopping", "Owner 正在停止，未接收新请求。")
		return
	}
	defer leave()
	if attachOK && !keyOK && (request.URL.Path == "/api/control/plan" || request.URL.Path == "/api/control/confirm" || request.URL.Path == "/api/control/reject" || request.URL.Path == "/api/control/revert-plan") {
		server.writeError(writer, http.StatusForbidden, "user_interaction_required", "需要当前用户界面的交互确认。")
		return
	}
	if request.Method != http.MethodGet && request.Method != http.MethodPost && request.Method != http.MethodPut && request.Method != http.MethodPatch {
		writer.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if path == "/api/connect" && request.Method == http.MethodPost {
		server.writeJSON(writer, http.StatusOK, map[string]any{"connected": true})
		return
	}
	if path == "/api/client/detach" && request.Method == http.MethodPost {
		server.ForgetClient(request.Header.Get("X-FreeAgent-Client"))
		server.writeJSON(writer, http.StatusOK, map[string]any{"detached": true})
		return
	}
	if path == "/api/events" && request.Method == http.MethodGet {
		server.events(writer, request)
		return
	}
	if server.attachAPI(writer, request) {
		return
	}
	// The attach capability is intentionally narrower than the interactive
	// Chat capability. All non-attach routes require the current launch key;
	// this prevents a token-only observer from reaching ordinary settings,
	// key, permission or conversation mutation handlers.
	if attachOK && !keyOK {
		server.writeError(writer, http.StatusForbidden, "user_interaction_required", "需要当前用户界面的交互确认。")
		return
	}
	if server.channelsAPI(writer, request) {
		return
	}
	if server.instancesAPI(writer, request) {
		return
	}
	if server.groupRoomAPI(writer, request) {
		return
	}
	if server.controlAPI(writer, request) {
		return
	}
	if server.commandsAPI(writer, request) {
		return
	}
	if server.settingsAPI(writer, request) {
		return
	}
	if server.publicSettingsAPI(writer, request) {
		return
	}
	if server.spacesAPI(writer, request) {
		return
	}
	if server.managementAPI(writer, request) {
		return
	}
	if server.conversationsAPI(writer, request) {
		return
	}
	if path == "/api/environment" && request.Method == http.MethodGet {
		config, revisions, err := server.settingsSnapshot()
		if err != nil {
			server.fail(writer, err)
			return
		}
		builtin := harness.EffectiveBuiltinTools(config)
		models := map[string]any{}
		keys := server.tasks.Keys()
		for id, model := range config.Models {
			entry := map[string]any{"provider": model.Provider, "model": model.Model, "capabilities": model.Capabilities,
				"expected_revisions": settingsRevision(revisions, "config.model:"+id),
				"key":                model.Key, "key_name": "", "missing": false, "provider_enabled": config.ProviderEnabled(model)}
			entry["reasoning_info"] = harness.OfficialReasoning(model)
			if model.Key != "" && keys != nil {
				profile, err := keys.Find(model.Key)
				if errors.Is(err, harness.ErrKeyNotFound) {
					entry["missing"] = true
				} else if err != nil {
					server.keyFailure(writer, err, http.StatusConflict)
					return
				} else {
					entry["key_name"] = profile.Name
					if profile.Protocol == harness.KeyProtocolOpenAICompatible && harness.OfficialDeepSeekEndpoint(profile.BaseURL) && (model.Model == "deepseek-flash" || model.Model == "deepseek-v4-pro") {
						entry["deepseek_tools"] = config.ProviderEnabled(model)
						entry["deepseek_status"] = config.DeepSeekStatus(model)
					}
				}
			}
			models[id] = entry
		}
		entry, _ := harness.PublicEntryFrom(request.Context())
		server.writeJSON(writer, http.StatusOK, map[string]any{
			"control_revisions":   revisions,
			"core_max_permission": config.CorePermissionLimit(),
			"delivery_available": func() bool {
				for _, connection := range config.Channels.Connections {
					if connection.Enabled {
						return true
					}
				}
				return false
			}(),
			"public_entry": public, "web_entrance": entry.Entrance, "remote_max_permission": func() harness.PermissionMode {
				if public && entry.Entrance == harness.LocalPassword {
					return config.LocalWebPolicy().MaxPermission
				}
				if public {
					return config.PublicWeb.Effective().MaxPermission
				}
				return ""
			}(),
			"workspace": config.Workspace, "environment": server.tasks.EnvironmentID(), "server_version": buildinfo.Version, "server_commit": buildinfo.Commit,
			"mailbox_paired": !public && server.tasks.MailboxPaired(),
			"models":         models, "auto": config.Auto.Enabled, "default_model": config.DefaultModel,
			"providers":        config.Providers,
			"permission_modes": []harness.PermissionMode{harness.PermissionNone, harness.PermissionAsk, harness.PermissionWorkspace, harness.PermissionFull},
			"capabilities":     server.tasks.CapabilityCatalog(),
			"enabled_tools":    map[string]bool{"file": builtin.File, "command_run": builtin.CommandRun && config.Commands.Enabled, "network": builtin.Network, "memory": builtin.Memory},
			"max_prompt_bytes": config.MaxContextBytes, "attachments": config.Attachments,
		})
		return
	}
	if server.attachmentsAPI(writer, request) {
		return
	}
	if server.mcpAPI(writer, request) {
		return
	}
	if server.skillsAPI(writer, request) {
		return
	}
	if server.extensionsAPI(writer, request) {
		return
	}
	if server.keysAPI(writer, request) {
		return
	}
	if server.serverPolicyAPI(writer, request) {
		return
	}
	if path == "/api/chats" {
		if request.Method == http.MethodGet {
			if request.URL.Query().Get("page") == "1" {
				server.conversationPage(writer, request)
				return
			}
			chats, err := server.tasks.Conversations(request.Context())
			if err != nil {
				server.fail(writer, err)
				return
			}
			filtered := make([]harness.Conversation, 0)
			for _, chat := range chats {
				if chat.Workspace == server.tasks.Config().Workspace {
					filtered = append(filtered, chat)
				}
			}
			server.writeJSON(writer, http.StatusOK, filtered)
			return
		}
		var body struct {
			Title   string `json:"title"`
			SpaceID string `json:"space_id"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if len([]rune(body.Title)) > 80 {
			server.writeError(writer, http.StatusBadRequest, "input", "对话名称过长。")
			return
		}
		if strings.TrimSpace(body.Title) == "" {
			body.Title = "新对话"
		}
		if body.SpaceID == "" {
			body.SpaceID = harness.LocalSpaceID
		}
		chat, err := server.tasks.NewConversationInSpace(request.Context(), body.SpaceID, body.Title)
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusCreated, chat)
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/chats/"), "/")
	if !strings.HasPrefix(path, "/api/chats/") || len(parts) > 2 || parts[0] == "" {
		http.NotFound(writer, request)
		return
	}
	chat := parts[0]
	if len(parts) == 2 && parts[1] == "activity" && request.Method == http.MethodGet {
		page, err := server.tasks.ChatActivities(request.Context(), chat, request.URL.Query().Get("run_id"), request.URL.Query().Get("before"))
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, page)
		return
	}
	if len(parts) == 2 && parts[1] == "raw" && request.Method == http.MethodGet {
		raw, err := server.tasks.ChatRaw(request.Context(), chat, request.URL.Query().Get("kind"), request.URL.Query().Get("key"))
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]string{"raw": raw})
		return
	}
	if len(parts) == 2 && parts[1] == "memory" && request.Method == http.MethodGet {
		selection, err := server.tasks.SelectedMemory(request.Context(), chat)
		if err != nil {
			server.fail(writer, err)
			return
		}
		type memoryEntry struct {
			Scope   harness.MemoryScope `json:"scope"`
			EntryID string              `json:"entry_id"`
			Title   string              `json:"title"`
			State   string              `json:"state"`
		}
		entries := make([]memoryEntry, 0, len(selection.Entries))
		for _, reference := range selection.Entries {
			entry, readErr := server.tasks.ReadMemory(request.Context(), chat, reference.Scope, reference.EntryID)
			item := memoryEntry{Scope: reference.Scope, EntryID: reference.EntryID, State: "unavailable"}
			if readErr == nil {
				item.Title, item.State = entry.Title, entry.State
			}
			entries = append(entries, item)
		}
		pins, pinErr := server.tasks.PinnedMemory(request.Context(), chat)
		if pinErr != nil {
			server.fail(writer, pinErr)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]any{
			"entries": entries, "knowledge": selection.Knowledge, "task_private": selection.TaskPrivate, "pins": pins,
		})
		return
	}
	if len(parts) == 1 && request.Method == http.MethodGet {
		payload, err := server.chatSnapshot(request.Context(), chat, request.URL.Query().Get("before"))
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, payload)
		return
	}
	if request.Method != http.MethodPost || len(parts) != 2 {
		http.NotFound(writer, request)
		return
	}
	if chat == "new" && parts[1] == "mentions" {
		server.mentions(writer, request, "")
		return
	}
	// Resolve workspace and Chat existence before every mutation.
	if _, err := server.tasks.Chat(request.Context(), chat, ""); err != nil {
		server.fail(writer, err)
		return
	}
	switch parts[1] {
	case "pin":
		var body struct {
			Pinned bool `json:"pinned"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if _, err := server.applyDirectControl(request.Context(), "", chat, harness.ControlPinConversation, map[string]any{
			"conversation_id": chat, "pinned": body.Pinned,
		}); err != nil {
			server.fail(writer, err)
			return
		}
		updated, err := server.tasks.Chat(request.Context(), chat, "")
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]any{"pinned": updated.Conversation.Pinned, "pinned_at": updated.Conversation.PinnedAt})
	case "title":
		var body struct {
			Title string `json:"title"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if _, err := server.applyDirectControl(request.Context(), "", chat, harness.ControlRenameConversation, map[string]any{
			"conversation_id": chat, "title": body.Title,
		}); err != nil {
			server.fail(writer, err)
			return
		}
		updated, err := server.tasks.Chat(request.Context(), chat, "")
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]string{"id": chat, "title": updated.Conversation.Title})
	case "exclude-memory":
		var body struct {
			PinID     string                   `json:"pin_id"`
			Entry     *harness.MemoryReference `json:"entry"`
			Knowledge *harness.MemoryScope     `json:"knowledge"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if body.PinID != "" {
			if body.Entry != nil || body.Knowledge != nil {
				server.writeError(writer, 400, "input", "一次只排除一个来源。")
				return
			}
			if err := server.tasks.ExcludePinnedMemory(request.Context(), chat, body.PinID); err != nil {
				server.fail(writer, err)
				return
			}
			server.writeJSON(writer, 200, map[string]bool{"removed": true})
			return
		}
		if body.Entry == nil && body.Knowledge == nil || body.Entry != nil && body.Knowledge != nil {
			server.writeError(writer, http.StatusBadRequest, "input", "记忆排除请求必须只指定一个目标。")
			return
		}
		removed, err := server.tasks.ExcludeMemory(request.Context(), chat, body.Entry, body.Knowledge)
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]bool{"removed": removed})
	case "model":
		var body struct {
			Model string `json:"model"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if _, err := server.applyDirectControl(request.Context(), "", chat, harness.ControlSetConversationModel, map[string]any{
			"conversation_id": chat, "model_id": body.Model,
		}); err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, map[string]bool{"saved": true})
	case "permission":
		var body struct {
			Mode      harness.PermissionMode `json:"mode"`
			Confirmed bool                   `json:"confirmed"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		selected, err := server.tasks.SelectedPermission(request.Context(), chat)
		if err != nil {
			server.fail(writer, err)
			return
		}
		if (body.Mode == harness.PermissionFull || body.Mode == harness.PermissionInherit) && selected.Mode != body.Mode && !body.Confirmed {
			server.fail(writer, harness.ErrFullAccessConfirmation)
			return
		}
		if _, applyErr := server.applyDirectControl(request.Context(), "", chat, harness.ControlSetSpacePermission, map[string]any{
			"conversation_id": chat, "mode": body.Mode,
		}); applyErr != nil {
			server.fail(writer, applyErr)
			return
		}
		selected, err = server.tasks.SelectedPermission(request.Context(), chat)
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, selected)
	case "capabilities":
		var body harness.CapabilitySelection
		if !server.readBody(writer, request, &body) {
			return
		}
		if _, err := server.applyDirectControl(request.Context(), "", chat, harness.ControlSetConversationCapabilities, map[string]any{
			"conversation_id": chat, "capabilities": body,
		}); err != nil {
			server.fail(writer, err)
			return
		}
		selected, err := server.tasks.SelectedCapabilities(request.Context(), chat)
		if err != nil {
			server.fail(writer, err)
			return
		}
		server.writeJSON(writer, http.StatusOK, selected)
	case "workflow":
		var body struct {
			Extension  string          `json:"extension"`
			Workflow   string          `json:"workflow"`
			Input      json.RawMessage `json:"input"`
			RequestKey string          `json:"request_key"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if strings.TrimSpace(body.Extension) == "" || strings.TrimSpace(body.Workflow) == "" ||
			body.RequestKey == "" || len(body.RequestKey) > 128 {
			server.writeError(writer, http.StatusBadRequest, "input", "workflow、扩展名称或提交标识无效。")
			return
		}
		var input any
		if len(body.Input) != 0 {
			if err := json.Unmarshal(body.Input, &input); err != nil {
				server.writeError(writer, http.StatusBadRequest, "input", "workflow 输入必须是有效 JSON。")
				return
			}
		}
		server.start(writer, chat, func(ctx context.Context) (harness.RunResult, error) {
			return server.tasks.RunWorkflow(ctx, chat, body.RequestKey, body.Extension, body.Workflow, input)
		})
	case "mentions":
		server.mentions(writer, request, chat)
	case "submit":
		var body struct {
			ModelID           string                       `json:"model_id,omitempty"`
			Reasoning         *harness.ReasoningSelection  `json:"reasoning,omitempty"`
			Prompt            string                       `json:"prompt"`
			RequestKey        string                       `json:"request_key"`
			Permission        harness.PermissionMode       `json:"permission"`
			ConfirmFullAccess bool                         `json:"confirm_full_access"`
			Capabilities      *harness.CapabilitySelection `json:"capabilities,omitempty"`
			Attachments       []string                     `json:"attachments,omitempty"`
		}
		if !server.readBody(writer, request, &body) {
			return
		}
		if strings.TrimSpace(body.Prompt) == "" || body.RequestKey == "" || len(body.RequestKey) > 128 ||
			len(body.Prompt) > server.tasks.Config().MaxContextBytes {
			server.writeError(writer, http.StatusBadRequest, "input", "任务为空、过长或缺少提交标识。")
			return
		}
		if body.Permission != "" {
			if err := body.Permission.Validate(); err != nil {
				server.writeError(writer, http.StatusBadRequest, "input", "权限模式无效。")
				return
			}
			if body.Permission == harness.PermissionFull && !body.ConfirmFullAccess {
				selected, err := server.tasks.SelectedPermission(request.Context(), chat)
				if err != nil {
					server.fail(writer, err)
					return
				}
				if selected.Mode != harness.PermissionFull {
					server.fail(writer, harness.ErrFullAccessConfirmation)
					return
				}
			}
		}
		server.submitWithReceipt(writer, request, chat, body.RequestKey, body.Prompt, harness.RunOptions{ModelID: body.ModelID, Permission: body.Permission, ConfirmFullAccess: body.ConfirmFullAccess, Capabilities: body.Capabilities, Attachments: body.Attachments, Reasoning: body.Reasoning}, func(ctx context.Context, accepted func(harness.Run)) (harness.RunResult, error) {
			// Explicit member reviews do not enable the legacy planning model.
			off := harness.DefaultCollaborationSettings()
			off.Mode = "off"
			return server.tasks.SubmitInteractive(ctx, chat, body.RequestKey, body.Prompt, harness.RunOptions{
				Accepted:      accepted,
				ModelID:       body.ModelID,
				Collaboration: &off, Permission: body.Permission, ConfirmFullAccess: body.ConfirmFullAccess,
				Capabilities: body.Capabilities, Attachments: body.Attachments, Reasoning: body.Reasoning,
			})
		})
	case "stop":
		active := server.cancelConversation(chat, "")
		server.writeJSON(writer, http.StatusOK, map[string]bool{"requested": active})
	case "continue", "preview", "confirm", "end":
		var run harness.Run
		var err error
		if target := request.URL.Query().Get("run_id"); target != "" {
			run, err = server.tasks.RunState(request.Context(), target)
			if err == nil && run.ConversationID != chat {
				err = harness.ErrPermissionDenied
			}
		} else {
			run, err = server.tasks.Latest(request.Context(), chat)
		}
		if err != nil {
			server.fail(writer, err)
			return
		}
		switch parts[1] {
		case "continue":
			server.start(writer, chat, func(ctx context.Context) (harness.RunResult, error) {
				return server.tasks.Continue(ctx, run.ID)
			})
		case "preview":
			preview, err := server.tasks.Preview(request.Context(), run.ID)
			if err != nil {
				server.fail(writer, err)
				return
			}
			server.writeJSON(writer, http.StatusOK, preview)
		case "confirm":
			var body struct {
				Confirmation harness.Confirmation `json:"confirmation"`
				Approved     bool                 `json:"approved"`
				Code         string               `json:"code"`
			}
			if !server.readBody(writer, request, &body) {
				return
			}
			if body.Confirmation.RunID != run.ID {
				server.fail(writer, harness.ErrApprovalChanged)
				return
			}
			server.start(writer, chat, func(ctx context.Context) (harness.RunResult, error) {
				if body.Confirmation.ControlOperationID != "" {
					return server.confirmControlProposal(ctx, chat, run.ID, body.Confirmation, body.Code, body.Approved)
				}
				return server.tasks.Confirm(ctx, run.ID, body.Confirmation, body.Approved)
			})
		case "end":
			var body struct {
				Acknowledge bool `json:"acknowledge"`
			}
			if !server.readBody(writer, request, &body) {
				return
			}
			if !body.Acknowledge {
				server.writeError(writer, http.StatusBadRequest, "confirmation", "结束任务需明确确认；已有作用和未知结果会保留。")
				return
			}
			if err := server.tasks.Abandon(request.Context(), run.ID); err != nil {
				server.fail(writer, err)
				return
			}
			server.writeJSON(writer, http.StatusOK, map[string]bool{"ended": true})

		}
	default:
		http.NotFound(writer, request)
	}
}

func (server *Server) conversationsAPI(writer http.ResponseWriter, request *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/api/conversations/"), "/")
	if !strings.HasPrefix(request.URL.Path, "/api/conversations/") || len(parts) < 2 || parts[0] == "" {
		return false
	}
	chatID := parts[0]
	if len(parts) == 4 && parts[1] == "requests" && parts[3] == "status" && request.Method == http.MethodGet {
		run, found, err := server.tasks.RequestStatus(request.Context(), chatID, parts[2])
		if err != nil {
			server.fail(writer, err)
			return true
		}
		if !found {
			item, exists, e := server.tasks.QueueStatus(server.executionContext(writer), chatID, parts[2])
			if e != nil {
				server.fail(writer, e)
				return true
			}
			server.writeJSON(writer, http.StatusOK, map[string]any{"found": exists && item.Ticket != nil, "request_key": parts[2], "status": item.Status})
			return true
		}
		server.writeJSON(writer, http.StatusOK, map[string]any{"found": true, "request_key": parts[2],
			"run_id": run.ID, "status": run.Status, "updated_at": run.UpdatedAt,
			"message": run.StopReason})
		return true
	}
	if len(parts) != 2 || request.Method != http.MethodPatch {
		return false
	}
	if _, err := server.tasks.Chat(request.Context(), chatID, ""); err != nil {
		server.fail(writer, err)
		return true
	}
	switch parts[1] {
	case "permission":
		var body struct {
			OwnerPrivate *bool                  `json:"owner_private"`
			Mode         harness.PermissionMode `json:"mode"`
			Confirmed    bool                   `json:"confirmed"`
		}
		if !server.readBody(writer, request, &body) {
			return true
		}
		selected, err := server.tasks.SelectedPermission(request.Context(), chatID)
		if err != nil {
			server.permissionFailure(writer, err)
			return true
		}
		if (body.Mode == harness.PermissionFull || body.Mode == harness.PermissionInherit) && selected.Mode != body.Mode && !body.Confirmed {
			server.permissionFailure(writer, harness.ErrFullAccessConfirmation)
			return true
		}
		args := map[string]any{"conversation_id": chatID, "mode": body.Mode}
		if body.OwnerPrivate != nil {
			selected.Mode = body.Mode
			selected.OwnerPrivate = *body.OwnerPrivate
			args["selection"] = selected
			delete(args, "mode")
		}
		if _, applyErr := server.applyDirectControl(request.Context(), "", chatID, harness.ControlSetSpacePermission, args); applyErr != nil {
			server.permissionFailure(writer, applyErr)
			return true
		}
		selection, err := server.tasks.SelectedPermission(request.Context(), chatID)
		if err != nil {
			server.fail(writer, err)
			return true
		}
		server.writeJSON(writer, http.StatusOK, map[string]any{"conversation_id": chatID, "permission": selection})
		return true
	case "title":
		var body struct {
			Title string `json:"title"`
		}
		if !server.readBody(writer, request, &body) {
			return true
		}
		if _, err := server.applyDirectControl(request.Context(), "", chatID, harness.ControlRenameConversation, map[string]any{
			"conversation_id": chatID, "title": body.Title,
		}); err != nil {
			server.fail(writer, err)
			return true
		}
		conversation, err := server.tasks.Conversations(request.Context())
		if err != nil {
			server.fail(writer, err)
			return true
		}
		for _, item := range conversation {
			if item.ID == chatID {
				server.writeJSON(writer, http.StatusOK, item)
				return true
			}
		}
		server.fail(writer, errors.New("conversation not found"))
		return true
	default:
		return false
	}
}

// executeAttachedOperation runs an attached owner operation that may contain
// Provider work while keeping it visible to cancellation and handoff. The
// response remains synchronous so the attached CLI receives the existing
// typed result instead of inventing a second polling protocol.
func (server *Server) executeAttachedOperation(writer http.ResponseWriter, chat string, execute func(context.Context) (any, error)) {
	server.executeAttachedOperationBound(writer, chat, "", execute)
}

func (server *Server) executeAttachedOperationBound(writer http.ResponseWriter, chat, binding string, execute func(context.Context) (any, error)) {
	execution, err := server.reserveContext(server.executionContext(writer), chat, binding)
	if err != nil {
		server.fail(writer, err)
		return
	}
	defer server.release(chat, execution)
	result, err := execute(execution.ctx)
	if run, ok := result.(harness.RunResult); ok {
		server.deliverResult(run)
	}
	if err != nil {
		server.fail(writer, err)
		return
	}
	server.writeJSON(writer, http.StatusOK, result)
}

func (server *Server) start(writer http.ResponseWriter, chat string, execute func(context.Context) (harness.RunResult, error)) {
	server.startBound(writer, chat, "", execute)
}

func (server *Server) startBound(writer http.ResponseWriter, chat, binding string, execute func(context.Context) (harness.RunResult, error)) {
	if err := server.dispatchBoundContext(server.executionContext(writer), chat, binding, execute); err != nil {
		server.fail(writer, err)
		return
	}
	server.writeJSON(writer, http.StatusAccepted, map[string]bool{"accepted": true})
}

func (server *Server) events(writer http.ResponseWriter, request *http.Request) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}
	listener := make(chan []byte, 32)
	server.mu.Lock()
	if len(server.listeners) >= 8 {
		server.mu.Unlock()
		writer.WriteHeader(http.StatusTooManyRequests)
		return
	}
	server.listeners[listener] = true
	server.mu.Unlock()
	defer func() {
		server.mu.Lock()
		delete(server.listeners, listener)
		server.mu.Unlock()
	}()
	writer.Header().Set("Content-Type", "text/event-stream")
	controller := http.NewResponseController(writer)
	send := func(raw []byte) error {
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := fmt.Fprintf(writer, "data: %s\n\n", raw)
		flusher.Flush()
		return err
	}
	controlFrame := func(kind string) []byte {
		server.mu.Lock()
		generation := server.generation
		server.mu.Unlock()
		raw, _ := json.Marshal(harness.Event{Kind: kind, Generation: generation, ServerVersion: buildinfo.Version})
		return raw
	}
	if send(controlFrame(harness.EventReconnect)) != nil {
		return
	}
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-server.ctx.Done():
			return
		case <-request.Context().Done():
			return
		case raw, ok := <-listener:
			if !ok || send(raw) != nil {
				return
			}
		case <-tick.C:
			if send(controlFrame(harness.EventHeartbeat)) != nil {
				return
			}
		}
	}
}

func (server *Server) readBody(writer http.ResponseWriter, request *http.Request, body any) bool {
	if request.Header.Get("Content-Type") != "application/json" {
		server.writeError(writer, http.StatusUnsupportedMediaType, "input", "请求格式无效。")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(body); err != nil || decoder.Decode(new(any)) != io.EOF {
		server.writeError(writer, http.StatusBadRequest, "input", "请求无效或过长。")
		return false
	}
	return true
}

func userError(err error) (string, string) {
	var failure *harness.CallError
	var approval *harness.LocalSettingsApproval
	switch {
	case errors.Is(err, harness.ErrOwnerLost):
		return "database_owner_lost", "数据库连接或执行所有权失效，Owner 已停止接收新任务。重新启动后核对保留的 UNKNOWN 记录。"
	case errors.As(err, &approval):
		command := "freeagent control confirm --operation " + approval.OperationID
		if approval.ConversationID != "" {
			command += " --conversation " + approval.ConversationID
		}
		return "local_confirmation_required", "提案已保留，未应用。在服务器本机执行：" + command
	case errors.Is(err, harness.ErrPublicLocalConfirmation):
		return "local_confirmation_required", "此操作需要服务器本机确认，尚未执行。"
	case errors.Is(err, harness.ErrPublicReauthentication):
		return "reauthentication_required", "此操作需要重新验证当前管理员密码，设置未保存。"
	case errors.Is(err, harness.ErrTelegramAdminChanged):
		return "telegram_admin_changed", "管理绑定、准入或待确认提案已变化。请核对最新预览。"
	case errors.Is(err, harness.ErrPublicSourceBlocked):
		return "current_source_blocked", "此配置会挡住当前远程来源，未保存。请先将当前来源加入白名单。"
	case errors.Is(err, harness.ErrInvalidExecutable):
		return "invalid_executable", "程序不存在、目标是链接或未通过路径检查。请选取实际可执行文件后重试。"
	case errors.Is(err, harness.ErrSandboxUnsupported):
		return "sandbox_unavailable", "当前主机沙箱不可用。请查看运行环境原因，或由用户明确选择 Full 宿主执行。"
	case errors.Is(err, harness.ErrHostExecutionRequiresFull):
		return "host_requires_full", "宿主命令需要 Full 权限，请检查空间与本次执行权限。"
	case errors.Is(err, harness.ErrSummaryStale):
		return "context_stale", "摘要来源已变化。请检查后重新生成或清除摘要；原始记录保留。"
	case errors.Is(err, harness.ErrConversationRetired):
		return "conversation_retired", "此会话已移到回收站或永久删除，请在回收站查看。"
	case errors.Is(err, harness.ErrManagementStale):
		return "management_stale", "会话或投递状态已变化，请更新预览后确认。"
	case errors.Is(err, harness.ErrUnknownResult):
		return "unknown", "结果未知。可能已有作用；请核对记录，不要直接重试。"
	case errors.Is(err, harness.ErrApprovalChanged):
		return "reconfirm", "变更已变化。请重新预览并确认。"
	case errors.Is(err, harness.ErrFullAccessConfirmation):
		return "permission_confirmation", "启用 Full access 需要明确确认。"
	case errors.Is(err, harness.ErrConfigChanged):
		return "config", "执行配置已变化。请核对后使用新配置继续；排队消息可退回输入框重新提交，已有执行记录保留。"
	case errors.Is(err, harness.ErrInvalidSpace):
		return "space_input", "空间名称需要 1 至 80 个字符，不能包含换行或控制字符。请修改后重试，草稿已保留。"
	case errors.Is(err, harness.ErrAttachmentLimit):
		return "attachment_limit", "附件数量或大小超过当前限制。请减少附件后重试，文字和附件草稿已保留。"
	case errors.Is(err, harness.ErrAttachment):
		return "attachment", "附件已失效或不属于当前会话，请移除或重新上传；文字草稿已保留。"
	case errors.Is(err, harness.ErrSnapshotIncomplete):
		return "snapshot_incomplete", "运行快照缺少当前版本所需的权限信息，未套用当前配置。"
	case errors.Is(err, harness.ErrContextLimit):
		return "context_budget", err.Error()
	case errors.Is(err, harness.ErrModelCapability):
		return "capability", "当前模型能力或上下文限额不足。"
	case errors.Is(err, harness.ErrForegroundQueueFull):
		return "queue_full", "等待队列或本会话等待位已满，未接收本次请求。"
	case errors.Is(err, harness.ErrForegroundExpired):
		return "queue_expired", "排队已超时，任务未执行。"
	case errors.Is(err, harness.ErrForegroundSettings):
		return "invalid_limits", "请核对并发任务、手动模型并发和 Provider 上限（1～32），等待任务（1～512），排队时间（1～1440 分钟）。"
	case errors.Is(err, harness.ErrActiveRun):
		return "busy", "存在未完成任务，请先继续、停止或明确结束。"
	case errors.Is(err, harness.ErrInputTargetEnded):
		return "input_target_ended", "本轮已经结束或暂停，这条消息仍保留在待发列表中。"
	case errors.Is(err, harness.ErrInputNotPending):
		return "input_not_pending", "这条消息已发送或取消，请查看最新记录。"
	case errors.Is(err, sql.ErrNoRows):
		return "missing", "记录不存在，请刷新会话。"
	case errors.Is(err, context.Canceled):
		return "stopped", "停止请求已处理，实际结果以记录为准。"
	case errors.As(err, &failure):
		if !failure.Certain {
			return "unknown", "Provider 结果未知，可能已处理请求；请核对记录，不要直接重试。"
		}
		switch failure.Category {
		case "authentication":
			return "provider_auth", "Provider 拒绝了这个 Key，请在 Key 管理中检查或重新输入。"
		case "permission":
			return "provider_permission", "Provider 拒绝访问，请检查模型与凭据权限。"
		case "quota":
			return "provider_quota", "Provider 额度不足，请处理额度后再发起新任务。"
		case "rate_limit":
			return "provider_rate", "Provider 限流。稍后可显式发起新任务；未自动重试。"
		case "context_limit":
			return "capability", "Provider 上下文限额不足，请缩小输入或选择合适模型。"
		case "capability", "usage":
			return "capability", "Provider 未满足声明的模型能力，未派发返回的工具。"
		case "output_limit":
			return "provider_output", "Provider 输出达到限额，片段不是最终回答，未执行其中的工具。"
		case "refusal", "content_filter":
			return "provider_refusal", "Provider 拒绝或过滤了请求，未执行其中的工具。"
		case "request", "redirect":
			return "provider_request", "Provider 拒绝请求，请检查模型配置与协议。"
		case "unavailable", "timeout":
			return "provider_unavailable", "Provider 暂时不可用。可显式发起新任务；未自动重试。"
		case "cancelled":
			return "stopped", "模型派发前已停止，实际操作记录仍会保留。"
		default:
			return "provider_failure", "Provider 返回确定性失败，请核对运行记录。"
		}
	case errors.Is(err, harness.ErrKeyNotFound):
		return "key_not_found", "找不到这个 Key 配置，可能已被删除。请在 Key 管理中重新选择。"
	case errors.Is(err, harness.ErrProviderDisabled):
		return "provider_disabled", "此 Provider 已关闭，请在 Provider 页开启或明确选择其他模型。"
	case errors.Is(err, harness.ErrKeyNeedsReentry):
		return "key_reentry", "这个 Key 需要重新输入，可能换了 Windows 用户或电脑。请在 Key 管理中重新输入。"
	case errors.Is(err, harness.ErrKeysBusy):
		return "keys_busy", "Key 文件正被另一个 FreeAgent 进程写入，请稍后重试。"
	case errors.Is(err, harness.ErrKeyNameExists):
		return "key_name_exists", "已有同名的 Key 配置，请换一个名称。"
	case errors.Is(err, harness.ErrKeysFormat):
		return "keys_format", "Key 文件格式无效，未做任何修改。"
	case errors.Is(err, harness.ErrPinnedLimit):
		return "pinned_limit", "置顶会话已达到 50 个上限，请先取消其他置顶。"
	case errors.Is(err, harness.ErrInvalidConversationTitle):
		return "invalid_title", "对话名称不能为空，不能超过 80 个字符或包含换行。"
	case errors.Is(err, harness.ErrControlWrongCode), errors.Is(err, harness.ErrControlConfirmationRequired),
		errors.Is(err, harness.ErrControlExpired):
		return "control_code", "控制确认码无效或已过期，请重新显示确认卡。"
	case errors.Is(err, harness.ErrControlRunConfirmation):
		return "control_run", "这项设置变更来自等待中的任务，请在该任务的确认卡中处理。"
	case errors.Is(err, harness.ErrControlStaleRevision):
		return "control_stale", "控制目标已变化，请重新读取并计划。"
	case errors.Is(err, harness.ErrCommandBusy):
		return "execution_profile_busy", err.Error()
	case errors.Is(err, harness.ErrControlBusy):
		return "control_busy", "当前执行阻止了这项配置变更，请先停止或等待相关任务结束。"
	case errors.Is(err, harness.ErrControlUserInteractionRequired):
		return "control_interaction", "需要当前用户界面的交互确认。"
	case errors.Is(err, harness.ErrExternalControlChange):
		return "external_control_change", "检测到配置或 Key 被 owner 外部修改，请先审核后再运行。"
	default:
		return "attention", "请求未完成，请核对任务状态和运行记录。"
	}
}

func (server *Server) fail(writer http.ResponseWriter, err error) {
	code, text := userError(err)
	server.writeError(writer, http.StatusConflict, code, text)
}

func (server *Server) writeError(writer http.ResponseWriter, status int, code, text string) {
	server.writeJSON(writer, status, map[string]string{"error": text, "code": code})
}

func (server *Server) writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
