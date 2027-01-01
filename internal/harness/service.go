package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var ErrContextLimit = errors.New("harness: current task exceeds context budget")
var ErrConfigChanged = errors.New("harness: run configuration changed; no call was dispatched")
var ErrTimeLimit = errors.New("harness: explicit collaboration time budget reached")
var errAwaitingApproval = errors.New("harness: waiting for user confirmation")
var errControlChangeApplied = errors.New("harness: control change applied for the next Run")

// StopReasonControlProposal marks a Run waiting on a model-proposed setting
// change, which needs the user's confirmation code as well as approval.
const StopReasonControlProposal = "control proposal requires user confirmation"

type ApprovalFunc func(context.Context, ToolCall, PreparedTool) (bool, error)
type EventFunc func(Event)

type Event struct {
	Seq            uint64         `json:"seq,omitempty"`
	Generation     string         `json:"generation,omitempty"`
	ServerVersion  string         `json:"server_version,omitempty"`
	Kind           string         `json:"kind"`
	Message        string         `json:"message,omitempty"`
	Activity       map[string]any `json:"activity,omitempty"`
	Tool           string         `json:"tool,omitempty"`
	Preview        string         `json:"preview,omitempty"`
	Sources        []MemoryUse    `json:"sources,omitempty"`
	ConversationID string         `json:"conversation_id,omitempty"`
	RunID          string         `json:"run_id,omitempty"`
	AttemptID      string         `json:"attempt_id,omitempty"`
	Purpose        string         `json:"purpose,omitempty"`
}

type Service struct {
	discussion           *LocalDiscussion
	member               *MemberProfile
	selectedReference    bool
	mailboxDelivery      *mailboxDelivery
	controlProposalScope func(context.Context, Run, string, json.RawMessage) error
	requestReferences    func(context.Context, Run) ([]ModelMessage, error)

	extensionTrigger   *ExtensionTrigger
	analysisOnly       bool
	roomTurn           *roomSourceTurn
	roomWork           *roomWorkClient
	analysisSource     json.RawMessage
	reasoning          *ReasoningSelection
	inputRequestID     string
	retryWait          func(context.Context, time.Duration) error
	verificationMode   bool
	childBudget        *ChildBudget
	continuationOf     string
	remoteEntry        *PublicEntry
	approvalBinding    string
	inputAttachments   []AttachmentRef
	mentionAttachments []AttachmentRef
	mentionParentChat  string
	commands           *commandSupervisor
	Store              *Store
	Model              ModelClient
	ModelFor           ModelFactory
	Tools              ToolRunner
	toolManager        *ToolRuntimeManager
	toolView           *RuntimeToolView
	toolPolicy         ToolPolicy
	Config             Config
	Approve            ApprovalFunc
	Emit               EventFunc
	Refresh            func() (Config, error)
	liveConfig         func() Config
	// Keys supplies the base URL recorded in each keyed model binding.
	Keys *KeyStore
	// A composition may hold the store's exclusive execution lease while
	// scheduling bounded calls. The normal single-task path never bypasses it.
	ownsLease              bool
	guard                  callGuard
	bindings               []ModelBinding
	runLimits              *ExecutionLimits
	selection              string
	onAccepted             func(Run)
	autoPolicy             *autoRunPolicy
	routing                []RoutingDecision
	callOverride           *ModelBinding
	activity               *executionActivity
	memory                 *memoryRunPolicy
	permission             *PermissionSelection
	channel                *ChannelRunOrigin
	capabilities           *CapabilitySelection
	skills                 *skillRuntime
	extensions             *extensionHost
	extensionPrepared      bool
	extensionInputRevision string
	extensionInputText     string
	contextProbe           bool
	extensionBlocks        []ExtensionBlock
	extensionUses          []ExtensionUse
	extensionToolDefs      []extensionRuntimeTool
	controlMu              *sync.Mutex
	// configMu guards Config replacement on a core shared by several
	// TaskService values; copies taken for a Run keep their own Config.
	configMu                  *sync.RWMutex
	control                   *ControlService
	controlErr                error
	controlToolsDisabled      bool
	controlToolsActive        bool
	controlDecision           *ControlAuthorization
	controlApproved           bool
	allowFrozenContinuation   bool
	compactionFailed          bool
	contextToolsDisabled      bool
	commandManagementDisabled bool
	serviceManagementDisabled bool
}

func (service *Service) bindCurrentToolView() {
	if service == nil || service.toolManager == nil || service.toolView != nil {
		return
	}
	if control, err := service.controlService(); err == nil {
		service.toolManager.SetControlGate(&control.gate)
	}
	// Acquire one immutable view, including its gate. Reading the manager's
	// mutable gate again would race with another Run binding its control gate.
	current := service.toolManager.Acquire()
	service.toolView = &RuntimeToolView{base: current.base,
		policy: service.permissionScopedPolicy(current.Policy()), gate: current.gate}
	service.toolPolicy = service.toolView.Policy()
	service.Tools = service.toolView
}

func (service *Service) permissionScopedPolicy(policy ToolPolicy) ToolPolicy {
	if service == nil {
		return policy
	}
	selection := PermissionSelection{Mode: effectiveExecutionSettings(service.Config).PermissionMode, Source: "default",
		ComputerFiles: service.Config.ComputerFiles, ComputerRoots: append([]string(nil), service.Config.ComputerRoots...)}
	if service.permission != nil {
		selection = *service.permission
	}
	profile, err := buildExecutionProfile(service.Config, selection)
	if err != nil {
		return policy
	}
	return toolPolicyForProfile(service.Config, profile)
}

func (service *Service) activeToolPolicy() ToolPolicy {
	if service.toolView != nil {
		return service.toolView.Policy()
	}
	if service.toolPolicy.Profile.Generation != "" {
		return service.toolPolicy
	}
	if service.toolManager != nil {
		return service.permissionScopedPolicy(service.toolManager.Acquire().Policy())
	}
	selection := PermissionSelection{Mode: effectiveExecutionSettings(service.Config).PermissionMode, Source: "default",
		ComputerFiles: service.Config.ComputerFiles, ComputerRoots: append([]string(nil), service.Config.ComputerRoots...)}
	if service.permission != nil {
		selection = *service.permission
	}
	profile, err := buildExecutionProfile(service.Config, selection)
	if err != nil {
		return ToolPolicy{EnabledTools: effectiveBuiltinToolSettings(service.Config), Commands: service.Config.Commands, HTTP: service.Config.HTTP,
			File:       FileAccessPolicy{ComputerFiles: service.Config.ComputerFiles, ComputerRoots: append([]string(nil), service.Config.ComputerRoots...)},
			Generation: effectiveToolGeneration(service.Config)}
	}
	return toolPolicyForProfile(service.Config, profile)
}

func (service *Service) globalToolPolicy() ToolPolicy {
	if service == nil {
		return ToolPolicy{}
	}
	if service.toolManager != nil {
		return service.toolManager.Acquire().Policy()
	}
	config := service.currentConfig()
	profile, err := executionProfileForConfig(config)
	if err == nil {
		return toolPolicyForProfile(config, profile)
	}
	return ToolPolicy{EnabledTools: effectiveBuiltinToolSettings(config), Commands: config.Commands, HTTP: config.HTTP,
		File: FileAccessPolicy{ComputerFiles: config.ComputerFiles,
			ComputerRoots: append([]string(nil), config.ComputerRoots...)},
		Generation: effectiveToolGeneration(config)}
}

// Writers always install a fresh Config value, so a returned copy stays
// valid after the lock is released.
func (service *Service) currentConfig() Config {
	if service.configMu == nil {
		return service.Config
	}
	service.configMu.RLock()
	defer service.configMu.RUnlock()
	return service.Config
}

func (service *Service) setConfig(config Config) {
	if service.configMu == nil {
		service.Config = config
		return
	}
	service.configMu.Lock()
	service.Config = config
	service.configMu.Unlock()
	if service.Store != nil {
		service.Store.scheduledMu.Lock()
		owner := service.Store.scheduled
		service.Store.scheduledMu.Unlock()
		if owner != nil {
			owner.configure()
		}
	}
}

// runCopy returns the per-Run copy of a shared core.
func (service *Service) runCopy() Service {
	if service.configMu != nil {
		service.configMu.RLock()
		defer service.configMu.RUnlock()
	}
	return *service
}

type RunResult struct {
	Maintenance bool     `json:"maintenance,omitempty"`
	Run         Run      `json:"run"`
	Answer      string   `json:"answer,omitempty"`
	Duplicate   bool     `json:"duplicate"`
	Evidence    Evidence `json:"evidence"`
}

func (service *Service) snapshot() (string, error) {
	return service.snapshotConfig(service.Config)
}

func (service *Service) snapshotConfig(config Config) (string, error) {
	bindings := service.bindings
	if len(bindings) == 0 {
		binding, err := service.newBinding(config, "")
		if err != nil {
			return "", err
		}
		bindings = []ModelBinding{binding}
	}
	if service.reasoning != nil {
		model := bindings[len(bindings)-1].Config
		if _, _, err := model.reasoningParameters(*service.reasoning); err != nil {
			return "", err
		}
	}
	permission := service.permission
	if permission == nil {
		mode := effectiveExecutionSettings(config).PermissionMode
		if mode == "" {
			mode = PermissionAsk
		}
		defaultPermission := PermissionSelection{Mode: mode, Source: "default"}
		permission = &defaultPermission
	}
	capabilities := service.capabilities
	if capabilities == nil {
		selected := defaultCapabilities(config)
		capabilities = &selected
	}
	policy := service.activeToolPolicy()
	profile := policy.Profile
	if profile.Generation == "" {
		var profileErr error
		profile, profileErr = buildExecutionProfile(config, *permission)
		if profileErr != nil {
			return "", profileErr
		}
		policy = toolPolicyForProfile(config, profile)
	}
	if err := profile.Validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(runSnapshot{ExtensionTrigger: service.extensionTrigger,
		Member:              service.member,
		Mailbox:             service.mailboxDelivery,
		SelectedReference:   service.selectedReference,
		ContinuationOf:      service.continuationOf,
		InputRequestID:      service.inputRequestID,
		CommandRulesVersion: 1,
		Config:              safetyConfig(config), Tools: service.snapshotToolDefinitions(), InputAttachments: service.inputAttachments,
		InstructionsHash: contentHash([]byte(config.instructionText)),
		Bindings:         bindings, Limits: service.runLimits, ChildBudget: service.childBudget,
		Auto: service.autoPolicy, Routing: service.routing,
		Memory: service.memory, Permission: permission, Capabilities: capabilities, Channel: service.channel,
		Reasoning:      service.reasoning,
		AnalysisOnly:   service.analysisOnly,
		RoomSources:    service.roomTurn != nil,
		RoomExecutor:   service.roomWork.identity(),
		AnalysisSource: service.analysisSource,
		ToolGeneration: policy.Generation, EnabledTools: policy.EnabledTools, CommandPolicy: policy.Commands, HTTPPolicy: policy.HTTP, FilePolicy: policy.File,
		ExecutionProfile: profile,
	})
	return string(raw), err
}

// snapshotToolDefinitions contains only the deterministic built-in surface.
// Extension, skill and memory tools are discovered from the frozen capability
// selection when the turn is prepared; persisting their process-discovered
// definitions would make a valid turn fail its own dispatch-config check.
func (service *Service) snapshotToolDefinitions() []ToolDefinition {
	if service.member != nil {
		return service.memberTools().Definitions()
	}
	if service.operationsDenied() {
		if service.controlToolsEnabled() {
			return (&controlTools{service: service}).controlDefinitions()
		}
		return nil
	}
	base := service.Tools
	if service.capabilities != nil {
		switch runtime := base.(type) {
		case *ToolRuntimeManager:
			base = runtime.Acquire().ForCapabilities(*service.capabilities)
		case *RuntimeToolView:
			base = runtime.ForCapabilities(*service.capabilities)
		case *RuntimeTools:
			base = runtime.ForCapabilities(*service.capabilities)
		}
	} else if manager, ok := base.(*ToolRuntimeManager); ok {
		base = manager.Acquire()
	}
	if base == nil {
		return nil
	}
	definitions := (commandInvocationTools{base: base, inv: commandInvocation{service: service}}).Definitions()
	if service.controlToolsEnabled() {
		definitions = append(definitions, (&controlTools{service: service, base: base}).controlDefinitions()...)
		if !service.contextToolsDisabled {
			definitions = append(definitions, contextToolDefinition())
		}
	}
	return definitions
}

func (service *Service) checkConfig(run Run) error {
	if err := service.checkMember(); err != nil {
		return err
	}
	if err := service.checkCurrentPermission(context.Background(), run); err != nil {
		return err
	}
	if service.allowFrozenContinuation {
		if service.controlToolsActive {
			control, err := service.controlService()
			if err != nil {
				return err
			}
			return control.CheckExternalChanges(context.Background())
		}
		return nil
	}
	return service.checkDispatchConfig(run, false)
}

func (service *Service) checkDispatchConfig(run Run, modelCall bool) error {
	if err := service.checkMember(); err != nil {
		return err
	}
	if modelCall {
		config, err := service.providerConfig()
		if err != nil {
			return err
		}
		binding, err := service.binding()
		if err != nil {
			return err
		}
		if err := config.requireProvider(binding.Config); err != nil {
			return err
		}
	}
	if err := service.checkCurrentPermission(context.Background(), run); err != nil {
		return err
	}
	if service.allowFrozenContinuation {
		if service.controlToolsActive {
			control, err := service.controlService()
			if err != nil {
				return err
			}
			return control.CheckExternalChanges(context.Background())
		}
		return nil
	}
	if service.Refresh == nil {
		if (modelCall || service.callOverride != nil) && service.autoPolicy != nil && !service.autoPolicy.authorized(service.Config) {
			return ErrAutoDisabled
		}
		return nil
	}
	current, err := service.Refresh()
	if err != nil {
		return ErrConfigChanged
	}
	binding, err := service.binding()
	if err != nil || current.Models[binding.ID] != binding.Config {
		return ErrConfigChanged
	}
	if (modelCall || service.callOverride != nil) && service.autoPolicy != nil && !service.autoPolicy.authorized(current) {
		return ErrAutoDisabled
	}
	snapshot, err := service.snapshotConfig(current)
	if err != nil || snapshot != run.ConfigJSON {
		return ErrConfigChanged
	}
	return nil
}

func (service *Service) validate(ctx context.Context) error {
	if ctx == nil || service == nil || service.Store == nil || (service.Model == nil && service.ModelFor == nil) || service.Tools == nil {
		return errors.New("harness: service and context are required")
	}
	if err := service.Config.Validate(); err != nil {
		return err
	}
	return ctx.Err()
}

func (service *Service) Run(ctx context.Context, conversationID, requestKey, prompt string) (RunResult, error) {
	if err := service.validate(ctx); err != nil {
		return RunResult{}, err
	}
	if service.controlToolsActive {
		control, err := service.controlService()
		if err != nil {
			return RunResult{}, err
		}
		if err := control.CheckExternalChanges(ctx); err != nil {
			return RunResult{}, err
		}
	}
	release, err := service.acquireConversation(conversationID)
	if err != nil {
		return RunResult{}, err
	}
	defer release()

	if len(prompt) > service.Config.MaxContextBytes {
		return RunResult{}, ErrContextLimit
	}
	conversation, err := service.Store.GetConversation(ctx, conversationID)
	if err != nil {
		return RunResult{}, err
	}
	if filepath.Clean(conversation.Workspace) != filepath.Clean(service.Config.Workspace) {
		return RunResult{}, errors.New("harness: conversation workspace does not match selected workspace")
	}
	if repeated, exists, err := service.Store.repeatedRun(ctx, conversationID, requestKey, prompt); err != nil {
		return RunResult{}, err
	} else if exists {
		if !sameInputAttachments(repeated.ConfigJSON, service.inputAttachments) {
			return RunResult{}, ErrRequestKey
		}
		saved, decodeErr := decodeRunSnapshot(repeated.ConfigJSON)
		if decodeErr != nil || string(mustJSON(saved.Reasoning)) != string(mustJSON(service.reasoning)) {
			return RunResult{}, ErrRequestKey
		}
		evidence, err := service.Store.Evidence(ctx, repeated.ID)
		return RunResult{Run: repeated, Answer: repeated.Output, Duplicate: true, Evidence: evidence}, err
	}
	if service.guard == nil {
		if err := service.Store.checkUncontrolled(ctx, conversationID); err != nil {
			return RunResult{}, err
		}
		if service.member == nil {
			copy := service.runCopy()
			if err := copy.bindMember(ctx, conversationID); err != nil {
				return RunResult{}, err
			}
			if copy.member != nil {
				service = &copy
			}
		}
	}
	if service.permission == nil {
		if err := service.resolvePermission(ctx, conversationID, "", false); err != nil {
			return RunResult{}, err
		}
	}
	if service.channel == nil && service.spaceContext() {
		if err := service.bindChannel(ctx, conversationID, nil); err != nil {
			return RunResult{}, err
		}
	}
	if err := service.selectMemory(ctx, conversationID, nil); err != nil {
		return RunResult{}, err
	}
	if service.capabilities == nil {
		selected := defaultCapabilities(service.Config)
		service.capabilities = &selected
	}
	modelID := conversation.ModelID
	if service.member != nil && modelID == "" {
		modelID = service.member.Model
	}
	if service.selection != "" {
		modelID = service.selection
	}
	bound, err := service.forTask(ctx, conversationID, modelID, prompt)
	if err != nil {
		return RunResult{}, err
	}
	service = bound
	service.bindCurrentToolView()
	if err := service.loadSkills(ctx, prompt); err != nil {
		return RunResult{}, err
	}
	snapshot, err := service.snapshot()
	if err != nil {
		return RunResult{}, err
	}
	if err := service.checkConfig(Run{ConfigJSON: snapshot}); err != nil {
		return RunResult{}, err
	}
	run, created, err := service.Store.CreateRun(ctx, conversationID, requestKey, prompt, snapshot)
	if err != nil {
		return RunResult{}, err
	}
	if service.onAccepted != nil {
		service.onAccepted(run)
	}
	if !created {
		evidence, err := service.Store.Evidence(ctx, run.ID)
		return RunResult{Run: run, Answer: run.Output, Duplicate: true, Evidence: evidence}, err
	}
	if service.inputRequestID != "" {
		service.channel = channelOriginFromJSON(run.ConfigJSON)
	}
	if service.remoteEntry != nil {
		if _, err := service.Store.db.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO NOTHING`, "run/remote/"+run.ID, string(mustJSON(service.remoteEntry))); err != nil {
			return RunResult{Run: run}, err
		}
	}
	warning, err := service.unresolvedWarning(ctx)
	if err != nil {
		_ = service.Store.FinishRun(ctx, run.ID, "stopped", "could not check unresolved operations")
		return RunResult{Run: run}, err
	}
	if warning != "" {
		service.event(Event{Kind: EventUnresolved, Message: warning})
	}
	service.event(Event{Kind: EventRunStarted, Message: run.ID, RunID: run.ID, ConversationID: run.ConversationID})
	return service.process(ctx, run)
}

// RunExtensionWorkflow executes one declared workflow inside an existing
// active Run. It reuses the Run snapshot and history, so Host API model calls
// are accounted for by the same Attempt and budget machinery as the parent
// turn. The method does not create a second task or persistence object.
func (service *Service) RunExtensionWorkflow(ctx context.Context, run Run, extensionID, workflowName string, input any) (string, map[string]any, error) {
	if err := service.validate(ctx); err != nil {
		return "", nil, err
	}
	if run.ID == "" || run.ConversationID == "" || run.Status != "running" {
		return "", nil, errors.New("harness: extension workflows require an active run")
	}
	bound, err := service.forRun(run)
	if err != nil {
		return "", nil, err
	}
	if bound.extensions == nil || bound.capabilities == nil ||
		!contains(bound.capabilities.Extensions, extensionID) {
		return "", nil, errors.New("harness: extension workflow is not enabled for this run")
	}
	history, err := bound.Store.ListMessages(ctx, run.ConversationID)
	if err != nil {
		return "", nil, err
	}
	return bound.extensions.workflow(ctx, extensionID, workflowName, run, input,
		modelHistory(history), bound)
}

func (service *Service) Continue(ctx context.Context, runID string) (RunResult, error) {
	if service != nil && service.Store != nil && service.Store.isMailboxRun(runID) {
		return RunResult{}, ErrControlledRun
	}
	if err := service.validate(ctx); err != nil {
		return RunResult{}, err
	}
	if service.controlToolsActive {
		control, err := service.controlService()
		if err != nil {
			return RunResult{}, err
		}
		if err := control.CheckExternalChanges(ctx); err != nil {
			return RunResult{}, err
		}
	}
	release, err := service.acquireParent(ctx, runID)
	if err != nil {
		return RunResult{}, err
	}
	defer release()

	run, err := service.Store.GetRun(ctx, runID)
	if err != nil {
		return RunResult{}, err
	}
	if service.guard == nil {
		if parent, err := service.Store.controlledParent(ctx, run.ID); err != nil || parent != "" {
			return RunResult{Run: run}, errors.Join(ErrControlledRun, err)
		}
	}
	if run.Status == "completed" {
		evidence, err := service.Store.Evidence(ctx, run.ID)
		return RunResult{Run: run, Answer: run.Output, Duplicate: true, Evidence: evidence}, err
	}
	if run.Status == "unknown" {
		return RunResult{Run: run}, ErrUnknownResult
	}
	bound, err := service.forRun(run)
	if err != nil {
		return RunResult{Run: run}, err
	}
	service = bound
	service.allowFrozenContinuation = run.Status == "waiting_confirmation" && service.hasPendingToolApproval(run.ID)
	if service.childSeconds() > 0 && run.ElapsedMS >= int64(service.childSeconds())*1000 {
		return RunResult{Run: run}, ErrTimeLimit
	}
	if service.childSteps() > 0 && run.Steps >= service.childSteps() {
		return RunResult{Run: run}, ErrStepLimit
	}
	if run.Status == "failed" || run.Status == "abandoned" {
		return RunResult{Run: run}, errors.New("harness: failed or abandoned runs cannot be continued")
	}
	snapshot, err := service.snapshot()
	if err != nil {
		return RunResult{}, err
	}
	if snapshot != run.ConfigJSON {
		return RunResult{Run: run}, ErrConfigChanged
	}
	if err := service.checkConfig(run); err != nil {
		return RunResult{Run: run}, err
	}
	attempts, err := service.Store.ListAttempts(ctx, runID)
	if err != nil {
		return RunResult{}, err
	}
	for _, attempt := range attempts {
		if isSupplementalAttempt(attempt) {
			continue
		}
		if attempt.Status == "unknown" || attempt.Status == "dispatched" {
			if resolved, err := service.Store.attemptReplaced(ctx, attempt); err != nil {
				return RunResult{Run: run}, err
			} else if resolved {
				continue
			}
			return RunResult{Run: run}, ErrUnknownResult
		}
	}
	if err := service.Store.FinishRun(ctx, run.ID, "running", ""); err != nil {
		return RunResult{}, err
	}
	run.Status = "running"
	service.event(Event{Kind: EventRunStarted, RunID: run.ID, ConversationID: run.ConversationID})
	return service.process(ctx, run)
}

func (service *Service) process(parent context.Context, run Run) (result RunResult, returnErr error) {
	if owner := service.Store.pgOwner; owner != nil {
		ctx, cancel := context.WithCancel(parent)
		stop := context.AfterFunc(owner.ctx, cancel)
		defer func() { stop(); cancel() }()
		parent = ctx
		if err := service.Store.db.ready(); err != nil {
			return result, err
		}
	}
	var directCommand bool
	if err := service.Store.db.QueryRowContext(parent, `SELECT EXISTS(SELECT 1 FROM fa.meta WHERE key=$1)`, directCommandPrefix+run.ID).Scan(&directCommand); err != nil {
		return result, err
	}
	clock := &runClock{parent: parent, store: service.Store, runID: run.ID,
		limit: time.Duration(service.childSeconds()) * time.Second, activity: service.activity}
	defer func() {
		returnErr = errors.Join(activeTimeout(parent, returnErr), clock.pause())
		persistCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if current, err := service.Store.GetRun(persistCtx, run.ID); err == nil {
			if current.Status == "running" && returnErr != nil {
				status := "stopped"
				if errors.Is(returnErr, ErrStepLimit) || errors.Is(returnErr, ErrContextLimit) || errors.Is(returnErr, ErrTimeLimit) ||
					errors.Is(returnErr, ErrParentBudget) || errors.Is(returnErr, ErrChildBudget) {
					status = "limited"
				}
				if errors.Is(returnErr, ErrUnknownResult) {
					status = "unknown"
				}
				var handedOff bool
				e := service.Store.db.QueryRowContext(persistCtx, `SELECT EXISTS(SELECT 1 FROM fa.meta WHERE starts_with(key,$1) AND document->>'run_id'=$2 AND document->>'handoff'='true')`, unresolvedPrefix, run.ID).Scan(&handedOff)
				if e == nil && handedOff && status == "stopped" {
					status = "failed"
					if errors.Is(parent.Err(), context.Canceled) {
						status = "abandoned"
					}
				}
				_ = service.Store.FinishRun(persistCtx, run.ID, status, safeError(returnErr))
				current, _ = service.Store.GetRun(persistCtx, run.ID)
			}
			result.Run = current
			if current.Status == "limited" {
				if _, err := service.Store.settleLimited(persistCtx, current); err != nil {
					returnErr = errors.Join(returnErr, err)
				}
				current, _ = service.Store.GetRun(persistCtx, run.ID)
				result.Run = current
			}
			result.Answer = current.Output
			if report, e := service.unresolvedReport(persistCtx, current); e != nil {
				returnErr = errors.Join(returnErr, e)
			} else if report != "" {
				result.Answer += "\n\n本轮已结束 · " + report
			}
			if report, e := service.omissionReport(persistCtx, current); e != nil {
				returnErr = errors.Join(returnErr, e)
			} else if report != "" {
				result.Answer += "\n\n" + report
			}
			evidence, err := service.Store.Evidence(persistCtx, run.ID)
			result.Evidence = evidence
			returnErr = errors.Join(returnErr, err)
			service.event(Event{Kind: EventRunSettled, Message: current.Status, RunID: run.ID, ConversationID: run.ConversationID})
			if current.Status != "waiting_confirmation" && current.Status != "running" {
				service.finishExtensions(persistCtx, current)
			}
		}
	}()
	if err := clock.resume(); err != nil {
		return result, err
	}
	for {
		ctx := clock.ctx
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if err := service.checkCurrentPermission(ctx, run); err != nil {
			return result, err
		}
		if _, err := service.adoptSteering(ctx, run); err != nil {
			return result, err
		}
		var attempts []Attempt
		var err error
		if directCommand || service.autoPolicy != nil {
			attempts, err = service.Store.ListAttempts(ctx, run.ID)
		} else {
			attempts, err = service.Store.unresolvedAttempts(ctx, run.ID)
		}
		if err != nil {
			return result, err
		}
		pending := false
		for _, attempt := range attempts {
			if resolved, err := service.Store.attemptReplaced(ctx, attempt); err != nil {
				return result, err
			} else if resolved {
				continue
			}
			if isSupplementalAttempt(attempt) {
				continue
			}
			switch attempt.Status {
			case "unknown", "dispatched":
				return result, ErrUnknownResult
			case "pending":
				if attempt.Kind != "tool" {
					return result, errors.New("harness: invalid pending attempt")
				}
				pending = true
				if err := service.executeTool(clock, run, attempt); err != nil {
					if errors.Is(err, ErrInputPending) {
						break
					}
					if errors.Is(err, errControlChangeApplied) {
						return result, nil
					}
					var notice *controlFlowNotice
					if errors.As(err, &notice) {
						updated, loadErr := service.Store.GetRun(parent, run.ID)
						if loadErr != nil {
							return result, loadErr
						}
						result.Run = updated
						result.Answer = notice.text
						return result, nil
					}
					if errors.Is(err, errAwaitingApproval) {
						return result, nil
					}
					return result, err
				}
				// Handoff may have settled later writes from this same batch.
				break
			}
		}
		if pending {
			continue
		}
		if directCommand {
			if len(attempts) != 1 || attempts[0].Kind != "tool" || attempts[0].Status != "finished" {
				return result, ErrUnknownResult
			}
			var observed ToolResult
			if json.Unmarshal([]byte(attempts[0].ResponseJSON), &observed) != nil {
				return result, ErrStoreFormat
			}
			status := "completed"
			if observed.IsError {
				status = "failed"
			}
			return result, service.Store.FinishRunOutput(ctx, run, status, "explicit user command", observed.Content)
		}
		if err := service.checkConfig(run); err != nil {
			return result, err
		}
		if err := service.prepareAuto(ctx, &run, attempts); err != nil {
			return result, err
		}
		request, err := service.buildContext(ctx, run)
		if err != nil {
			return result, err
		}
		_, response, err := service.generate(ctx, run, request)
		if errors.Is(err, ErrInputPending) {
			continue
		}
		if err != nil {
			return result, err
		}
		if len(response.ToolCalls) == 0 {
			saved, loadErr := service.Store.GetRun(ctx, run.ID)
			if loadErr != nil {
				return result, loadErr
			}
			if saved.Status == "running" {
				continue
			}
			service.event(Event{Kind: EventRunCompleted})
			return result, nil
		}
	}
}

// embed is the model-side boundary for extension Host API embedding calls.
// It deliberately reuses model Attempts and the existing call guard; vectors
// are recorded as an auxiliary response and never become chat messages.
func (service *Service) embed(ctx context.Context, run Run, purpose string, inputs []string) (EmbeddingResponse, error) {
	if len(inputs) == 0 || len(inputs) > 128 {
		return EmbeddingResponse{}, &CallError{Certain: true, Category: "request",
			Message: "embedding input count is out of range"}
	}
	totalBytes := 0
	for _, input := range inputs {
		if input == "" || len(input) > 1<<20 {
			return EmbeddingResponse{}, &CallError{Certain: true, Category: "request",
				Message: "embedding input is out of range"}
		}
		totalBytes += len(input)
		if totalBytes > 4<<20 {
			return EmbeddingResponse{}, &CallError{Certain: true, Category: "request",
				Message: "embedding inputs exceed the limit"}
		}
	}
	limits, binding, err := service.requestLimits()
	if err != nil {
		return EmbeddingResponse{}, err
	}
	if binding.Config.EffectiveCapabilities().Embeddings != "supported" {
		return EmbeddingResponse{}, errExtensionUnavailable
	}
	request := ModelRequest{ModelID: binding.ID, ModelRevision: binding.Revision,
		Purpose: purpose, Inputs: append([]string(nil), inputs...), MaxOutputTokens: 1}
	raw, err := json.Marshal(request)
	if err != nil {
		return EmbeddingResponse{}, err
	}
	if len(raw) > limits.MaxContextBytes {
		return EmbeddingResponse{}, ErrContextLimit
	}
	if err := service.checkDispatchConfig(run, true); err != nil {
		return EmbeddingResponse{}, err
	}
	release, err := service.Store.acquireModel(ctx, binding.Config.Key)
	if err != nil {
		return EmbeddingResponse{}, err
	}
	defer release()
	attempt, err := service.Store.startGuardedModel(ctx, run, string(raw), service.childSteps(), service.guard)
	if err != nil {
		return EmbeddingResponse{}, err
	}
	client, err := service.modelClient()
	if err != nil {
		return EmbeddingResponse{}, err
	}
	embedder, ok := client.(EmbeddingClient)
	if !ok {
		failure := &CallError{Certain: true, Category: "capability",
			Message: "selected model has no embedding adapter"}
		saveErr := service.Store.failModel(ctx, run, attempt, ModelResponse{Failure: failure}, failure,
			service.guard, 0)
		return EmbeddingResponse{}, errors.Join(failure, saveErr)
	}
	response, callErr := embedder.Embed(ctx, binding.Config.Model, inputs)
	modelResponse := ModelResponse{Vectors: response.Vectors, Usage: response.Usage, Provider: response.Provider}
	responseRaw, _ := json.Marshal(modelResponse)
	outputSize := len(responseRaw)
	if callErr != nil {
		var certainty *CallError
		if errors.As(callErr, &certainty) && certainty.Certain {
			saveErr := service.Store.failModel(ctx, run, attempt, modelResponse, certainty,
				service.guard, outputSize)
			return EmbeddingResponse{}, errors.Join(callErr, saveErr)
		}
		saveErr := service.Store.markUnknown(ctx, attempt, "embedding outcome unknown", string(responseRaw))
		return EmbeddingResponse{}, errors.Join(ErrUnknownResult, callErr, saveErr)
	}
	if len(response.Vectors) != len(inputs) {
		failure := &CallError{Certain: true, Category: "protocol",
			Message: "embedding adapter returned the wrong vector count"}
		saveErr := service.Store.failModel(ctx, run, attempt, modelResponse, failure,
			service.guard, outputSize)
		return EmbeddingResponse{}, errors.Join(failure, saveErr)
	}
	outputErr := service.recordOutput(ctx, attempt, outputSize, false)
	if outputErr != nil && !isOutputLimit(outputErr) {
		saveErr := service.Store.markUnknown(ctx, attempt, "embedding output accounting stopped", string(responseRaw))
		return EmbeddingResponse{}, errors.Join(outputErr, saveErr)
	}
	saveErr := service.Store.saveGuardedModel(ctx, run, attempt, modelResponse, service.guard, outputSize)
	if saveErr != nil && !isOutputLimit(saveErr) {
		return EmbeddingResponse{}, saveErr
	}
	return response, errors.Join(outputErr, saveErr)
}

// All model work, including bounded routing/planning/synthesis, uses this
// dispatch and persistence boundary. Auxiliary responses stay in Attempts.
func (service *Service) generate(ctx context.Context, run Run, request ModelRequest) (Attempt, ModelResponse, error) {
	if service.roomWork != nil && request.Purpose != "" {
		return Attempt{}, ModelResponse{}, ErrControlledRun
	}
	if service.roomTurn != nil {
		if !service.analysisOnly || request.Purpose != "" {
			return Attempt{}, ModelResponse{}, ErrPermissionDenied
		}
		if err := service.roomTurn.authorize(ctx, service); err != nil {
			return Attempt{}, ModelResponse{}, err
		}
	}
	if service.operationsDenied() {
		request.Tools, request.Extensions = nil, nil
		if request.Purpose == "" {
			request.Tools = service.passiveDefinitions()
			// These uses describe already prepared passive context, not Host
			// permissions. Keep its provenance in the persisted request.
			request.Extensions = append([]ExtensionUse(nil), service.extensionUses...)
		}
		request.DenyOperations = true
	}
	if request.SupplementalKey == "" && request.Purpose != "" && request.Purpose != "compaction" && request.Purpose != "verification" {
		messages, uses, err := service.memoryContext(ctx, run)
		if err != nil {
			return Attempt{}, ModelResponse{}, err
		}
		request.Messages = append(request.Messages, messages...)
		request.Memory = uses
	}
	limits, binding, err := service.requestLimits()
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	if request.Reasoning == nil {
		selection := binding.Config.Capabilities.Reasoning.Default
		if request.Purpose != "" || service.analysisOnly {
			selection = binding.Config.Capabilities.Reasoning.Auxiliary
		} else if service.reasoning != nil {
			selection = *service.reasoning
		}
		if binding.Config.Capabilities.Reasoning.Control != "" || service.reasoning != nil {
			request.Reasoning = &selection
		}
	}
	if request.Reasoning != nil {
		if _, _, err := binding.Config.reasoningParameters(*request.Reasoning); err != nil {
			return Attempt{}, ModelResponse{}, err
		}
	}
	if request.ModelID != binding.ID || request.ModelRevision != binding.Revision ||
		request.MaxOutputTokens < 1 || request.MaxOutputTokens > limits.MaxOutputTokens ||
		request.Purpose != "" && request.Purpose != "verification" && len(request.Tools) != 0 ||
		binding.Config.Capabilities.Tools == "none" && len(request.Tools) != 0 {
		return Attempt{}, ModelResponse{}, ErrModelCapability
	}
	var rebuild func(*ConversationSummary) (ModelRequest, error)
	if service.roomWork != nil {
		request, err = service.roomWork.request(ctx, service, run, request)
	} else if service.roomTurn != nil {
		// No normal history, passive extensions, attachments or private reference injectors.
		request.Extensions = nil
		request.Memory = nil
		off := false
		request.WebSearch = &off
	} else if request.Purpose == "" {
		request, err = service.prepareContextRequest(ctx, run, request, binding, &rebuild)
	} else if request.SupplementalKey == "" && request.Purpose != "compaction" && request.Purpose != "verification" {
		request, err = service.prepareExtensionStep(ctx, run, request)
		if err == nil {
			request, err = service.prepareAttachmentRequest(ctx, run, binding.Config, request)
		}
	} else if request.Purpose == "compaction" && len(request.Tools)+len(request.Memory)+len(request.Extensions) != 0 {
		err = ErrModelCapability
	}
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	if err := validateModelRequest(binding.Config, request); err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	usage, err := service.requestUsage(run, request)
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	if request.Purpose == "" {
		if err := service.recordContextUsage(ctx, run, usage); err != nil {
			return Attempt{}, ModelResponse{}, err
		}
	}
	if budgetErr := usage.budgetError(); budgetErr != nil {
		return Attempt{}, ModelResponse{}, budgetErr
	}
	usage.Sources = contextRequestSources(request)
	request.ContextUsage = &usage
	raw, err = json.Marshal(request)
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	return service.dispatchModel(ctx, run, request, raw, rebuild, false)
}

func (service *Service) dispatchModel(ctx context.Context, run Run, request ModelRequest, raw []byte, rebuild func(*ConversationSummary) (ModelRequest, error), retried bool) (Attempt, ModelResponse, error) {
	binding, err := service.binding()
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	var client ModelClient
	if service.roomWork != nil {
		client = service.roomWork
	} else if client, err = service.modelClient(); err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	if err := service.checkDispatchConfig(run, true); err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	release, err := service.Store.acquireModel(ctx, binding.Config.Key)
	if err != nil {
		return Attempt{}, ModelResponse{}, err
	}
	released := false
	releaseSlot := func() {
		if !released {
			release()
			released = true
		}
	}
	defer releaseSlot()
	attempt, err := service.Store.startGuardedModel(ctx, run, string(raw), service.childSteps(), service.guard)
	if err != nil {
		return attempt, ModelResponse{}, err
	}
	if len(request.Memory) != 0 {
		service.event(Event{Kind: EventMemorySources, Sources: request.Memory})
	}
	modelEvent := func(kind, text string) {
		service.event(Event{Kind: kind, Message: text, RunID: run.ID,
			ConversationID: run.ConversationID, AttemptID: attempt.ID, Purpose: request.Purpose})
	}
	modelEvent(EventModelStarted, request.ModelID)
	streamBytes := 0
	var streamText strings.Builder
	callCtx, cancelCall := context.WithCancel(ctx)
	var streamErr error
	providerStarted := time.Now()
	response, callErr := client.Generate(callCtx, request, func(text string) {
		streamBytes += len(text)
		if streamText.Len()+len(text) <= maxModelResponseBytes {
			streamText.WriteString(text)
		}
		if service.guard != nil {
			persistCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
			streamErr = errors.Join(streamErr, service.recordOutput(persistCtx, attempt, streamBytes, false))
			done()
			if streamErr != nil {
				cancelCall()
			}
		}
		if request.Purpose == "" {
			modelEvent(EventModelText, text)
		}
	})
	response.LatencyMS = max(0, time.Since(providerStarted).Milliseconds())
	if service.mailboxDelivery != nil && errors.Is(context.Cause(ctx), ErrTimeLimit) {
		persist, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		code := "mailbox_limit_reached"
		if callErr != nil {
			code = "mailbox_model_result_lost"
		}
		failure := &CallError{Category: "mailbox_limit", Code: code, Certain: callErr == nil, Retryable: false, Message: "mailbox execution time limit reached; an unreceived response may still be billed"}
		return attempt, response, errors.Join(ErrTimeLimit, service.Store.failModel(persist, run, attempt, response, failure, service.guard, len(mustJSON(response))))
	}
	if callErr != nil && response.Content == "" {
		response.Content = streamText.String()
	}
	cancelCall()
	persistCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	responseRaw, _ := json.Marshal(response)
	outputSize := max(streamBytes, len(responseRaw))
	outputErr := errors.Join(streamErr, service.recordOutput(persistCtx, attempt, outputSize, false))
	if outputErr != nil && !isOutputLimit(outputErr) {
		modelEvent(EventModelInterrupted, "output accounting stopped")
		saveErr := service.Store.markUnknown(persistCtx, attempt, "output accounting stopped; result must be inspected")
		return attempt, response, errors.Join(outputErr, saveErr)
	}
	if callErr != nil {
		modelEvent(EventModelInterrupted, "response was not retained as a final answer")
		var certainty *CallError
		if errors.As(callErr, &certainty) && certainty.Certain {
			saveErr := service.Store.failModel(persistCtx, run, attempt, response, certainty, service.guard, outputSize)
			if saveErr == nil && outputErr == nil && certainty.Category != "context_limit" && service.canRetryModel(ctx, request, response, certainty) {
				releaseSlot()
				return service.retryModel(ctx, run, attempt, request, response, certainty, rebuild)
			}
			if saveErr == nil && outputErr == nil && !retried && rebuild != nil && AutomaticCompactionEnabled(service.Config) && service.Config.ModelRetries > 0 && (request.Recovery == nil || request.Recovery.Number < service.Config.ModelRetries) && certainty.Category == "context_limit" && streamBytes == 0 && response.Content == "" && len(response.ToolCalls) == 0 && len(response.ProviderItems) == 0 && ctx.Err() == nil {
				releaseSlot()
				recovery := ModelRecovery{Root: attempt.ID, Previous: attempt.ID, Number: 1, Reason: "context_limit", Fingerprint: contentHash([]byte(attempt.RequestJSON))}
				if request.Recovery != nil {
					recovery.Root = request.Recovery.Root
					recovery.Number = request.Recovery.Number + 1
				}
				if err := service.Store.reserveModelRetry(ctx, run, recovery, service.Config.ModelRetries); err != nil {
					return attempt, response, err
				}
				var retryRequest ModelRequest
				compact, err := service.recoverContext(ctx, run, "provider_refusal", func(summary *ConversationSummary) error {
					var e error
					retryRequest, e = rebuild(summary)
					if e != nil {
						return e
					}
					u, e := service.requestUsage(run, retryRequest)
					if e != nil {
						return e
					}
					return u.budgetError()
				})
				if compactionMayFallback(err) || err == nil && !compact.Changed {
					var omitErr error
					retryRequest, omitErr = service.emergencyContext(ctx, run, request, true)
					if omitErr == nil {
						err = nil
						compact.Changed = true
					}
				}
				if err == nil && !compact.Changed {
					err = fmt.Errorf("%w: provider refused context; no compressible progress", ErrContextLimit)
				}
				if err != nil {
					current, loadErr := service.Store.GetRun(persistCtx, run.ID)
					if loadErr == nil && current.Status == "running" {
						_ = service.Store.FinishRun(persistCtx, run.ID, "failed", safeError(callErr))
					}
					return attempt, response, errors.Join(callErr, err)
				}
				retryUsage, err := service.requestUsage(run, retryRequest)
				if err != nil {
					return attempt, response, err
				}
				if err := service.recordContextUsage(ctx, run, retryUsage); err != nil {
					return attempt, response, err
				}
				retryRequest.Recovery = &recovery
				retryRaw, err := json.Marshal(retryRequest)
				if err != nil {
					return attempt, response, err
				}
				service.event(Event{Kind: EventContextRetry, RunID: run.ID, ConversationID: run.ConversationID, Message: "definite provider context refusal; retrying once after compaction"})
				return service.dispatchModel(ctx, run, retryRequest, retryRaw, rebuild, true)
			}
			return attempt, response, errors.Join(callErr, outputErr, saveErr)
		}
		var record []string
		if certainty != nil || response.Content != "" {
			failure := response
			failure.ToolCalls, failure.Failure = nil, certainty
			if raw, err := json.Marshal(failure); err == nil {
				record = []string{string(raw)}
			}
		}
		saveErr := service.Store.markUnknown(persistCtx, attempt, "model outcome unknown", record...)
		if saveErr == nil && outputErr == nil && service.canRetryModel(ctx, request, response, certainty) {
			releaseSlot()
			return service.retryModel(ctx, run, attempt, request, response, certainty, rebuild)
		}
		return attempt, response, errors.Join(ErrUnknownResult, outputErr, saveErr)
	}
	responseErr := validateResponse(response)
	if responseErr == nil {
		if controlErr := controlResponseError(response, request.Tools); controlErr != nil {
			responseErr = controlErr
		}
	}
	if responseErr == nil && (len(request.Tools) == 0 && len(response.ToolCalls) != 0 ||
		binding.Config.EffectiveCapabilities().ParallelTools == "none" && len(response.ToolCalls) > 1) {
		responseErr = ErrModelCapability
	}
	if responseErr == nil && binding.Config.EffectiveCapabilities().Usage == "required" && response.Usage == nil {
		responseErr = ErrModelCapability
	}
	if responseErr != nil {
		modelEvent(EventModelInterrupted, "invalid or incomplete response")
		var certain *CallError
		if errors.As(responseErr, &certain) && certain != nil && certain.Certain {
			saveErr := service.Store.failModel(persistCtx, run, attempt, response, certain, service.guard, outputSize)
			return attempt, response, errors.Join(responseErr, saveErr)
		}
		reason := "invalid or incomplete model response"
		if responseErr != nil {
			reason += ": " + safeError(responseErr)
		}
		saveErr := service.Store.markUnknown(persistCtx, attempt, reason)
		return attempt, response, errors.Join(responseErr, saveErr)
	}
	saveErr := service.Store.saveGuardedModel(persistCtx, run, attempt, response, service.guard, outputSize)
	if saveErr != nil && !isOutputLimit(saveErr) {
		modelEvent(EventModelInterrupted, "response persistence failed")
		return attempt, response, saveErr
	}
	if saveErr == nil {
		if err := service.observeContextUsage(persistCtx, run, attempt, request, response); err != nil {
			return attempt, response, err
		}
	}
	attempt.Status, attempt.ResponseJSON = "finished", string(responseRaw)
	modelEvent(EventModelFinished, "")
	outputErr = errors.Join(outputErr, saveErr)
	if outputErr != nil {
		return attempt, response, errors.Join(outputErr, service.Store.FinishRun(persistCtx, run.ID, "limited", safeError(outputErr)))
	}
	return attempt, response, nil
}

func (service *Service) executeTool(clock *runClock, run Run, attempt Attempt) error {
	return service.executeToolWithContext(clock.ctx, clock.parent, run, attempt,
		func() error { return clock.pause() },
		func() error { return clock.resume() },
		func() context.Context { return clock.ctx }, false, true)
}

// executeToolWithContext is shared by the normal model path and Host API
// calls made by an extension. The latter is already inside an active turn, so
// it must not replace or pause the turn clock.
func (service *Service) executeToolWithContext(ctx, parent context.Context, run Run, attempt Attempt,
	pause func() error, resume func() error, current func() context.Context,
	rejectWithoutApproval, recordMessage bool) error {
	if err := service.checkConfig(run); err != nil {
		return err
	}
	var storedStatus string
	if err := service.Store.db.QueryRowContext(ctx, `SELECT status FROM fa.attempts WHERE id=$1 AND run_id=$2`, attempt.ID, run.ID).Scan(&storedStatus); err != nil {
		return err
	}
	if storedStatus == "finished" {
		return nil
	}
	var call ToolCall
	if err := json.Unmarshal([]byte(attempt.RequestJSON), &call); err != nil {
		return errors.New("harness: corrupt pending tool call")
	}
	if service.operationsDenied() && !service.passiveToolAllowed(call.Name) {
		return ErrPermissionDenied
	}
	if service.roomWork != nil && !service.roomWork.allowed(call.Name) {
		return ErrPermissionDenied
	}
	prepared, err := service.runtimeTools(run.ID, attempt.ID).Prepare(ctx, call)
	if err == nil && prepared.release != nil {
		defer prepared.release()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		var notice *controlFlowNotice
		if errors.As(err, &notice) {
			result := ToolResult{Content: notice.text, IsError: true}
			if saveErr := service.Store.settleControlProposal(ctx, run, attempt, result, false, "control_not_available", "completed", notice.text); saveErr != nil {
				return saveErr
			}
			return notice
		}
		result := ToolResult{Content: "tool validation error: " + safeError(err), IsError: true}
		if recordMessage {
			return service.Store.saveTool(ctx, run, attempt, call, result)
		}
		return service.Store.saveToolNoMessage(ctx, run, attempt, call, result)
	}
	if prepared.Effect == EffectModify {
		replay, replayErr := service.replayUnresolved(ctx, run, call)
		if replayErr != nil {
			return replayErr
		}
		if replay {
			prepared.userConfirmation = true
			prepared.Preview = "原操作结果仍未确认。再次执行可能产生重复作用，请先核查。\n" + prepared.Preview
		}
	}
	if prepared.controlProposal {
		if service.controlDecision != nil {
			control, controlErr := service.controlService()
			if controlErr != nil {
				return controlErr
			}
			decision, controlErr := control.decideControlChange(ctx, prepared.controlOperationID, *service.controlDecision, service.controlApproved, true)
			if controlErr != nil {
				return controlErr
			}
			content := "control proposal rejected; no setting was changed"
			if decision.Applied {
				content = "control change applied; it takes effect in the next Run"
			}
			result := ToolResult{Content: content, IsError: !decision.Applied}
			if err := service.Store.settleControlProposal(ctx, run, attempt, result, decision.Applied, "control_change_applied_next_run"); err != nil {
				return err
			}
			if decision.Applied {
				return errControlChangeApplied
			}
			return nil
		}
		if err := pause(); err != nil {
			return err
		}
		if control, err := service.controlService(); err == nil {
			if op, ok := control.operationForAttempt(attempt.ID); ok && detachesBeforeDelivery(op) {
				if err := service.Store.FinishRun(parent, run.ID, "waiting_confirmation", StopReasonControlProposal); err != nil {
					return err
				}
				if err := control.detachProposal(parent, op.Operation.ID); err != nil {
					return err
				}
				return errAwaitingApproval
			}
		}
		service.event(Event{Kind: EventControlConfirmation, Tool: call.Name, Preview: prepared.Preview,
			RunID: run.ID, ConversationID: run.ConversationID, AttemptID: attempt.ID})
		if err := service.Store.FinishRun(parent, run.ID, "waiting_confirmation", StopReasonControlProposal); err != nil {
			return err
		}
		return errAwaitingApproval
	}
	if (prepared.Execute == nil && prepared.ExecuteRecorded == nil && prepared.executeTransaction == nil) ||
		(prepared.Effect != EffectRead && prepared.Effect != EffectModify) ||
		prepared.preauthorized && prepared.executeTransaction == nil {
		return errors.New("harness: invalid tool execution boundary")
	}
	extensionAsk, extensionDeny, err := service.checkOperation(ctx, run, call, prepared)
	if err != nil {
		return err
	}
	if extensionDeny != "" {
		if prepared.controlProposal {
			if control, controlErr := service.controlService(); controlErr == nil {
				_ = control.withdrawProposal(prepared.controlOperationID, "extension_denied")
			}
		}
		result := ToolResult{Content: "operation denied by extension: " + extensionDeny, IsError: true}
		if recordMessage {
			return service.Store.saveTool(ctx, run, attempt, call, result)
		}
		return service.Store.saveToolNoMessage(ctx, run, attempt, call, result)
	}
	if service.roomWork != nil {
		service.roomWork.approval(call, &prepared)
	}
	if service.member != nil && service.childBudget != nil && prepared.Effect == EffectModify {
		prepared.userConfirmation = true
	}
	if service.needsApproval(prepared) || extensionAsk {
		if service.mailboxDelivery != nil {
			return service.Store.saveTool(ctx, run, attempt, call, ToolResult{IsError: true, Content: "未执行：该读取需要审批"})
		}
		if err := pause(); err != nil {
			return err
		}
		service.event(Event{Kind: EventConfirmation, Tool: call.Name, Preview: prepared.Preview,
			RunID: run.ID, ConversationID: run.ConversationID, AttemptID: attempt.ID})
		if service.Approve == nil {
			if rejectWithoutApproval {
				result := ToolResult{Content: "tool call rejected: approval handler is unavailable; operation was not dispatched", IsError: true}
				if recordMessage {
					return service.Store.saveTool(ctx, run, attempt, call, result)
				}
				return service.Store.saveToolNoMessage(ctx, run, attempt, call, result)
			}
			if err := service.Store.FinishRun(parent, run.ID, "waiting_confirmation", "user confirmation required"); err != nil {
				return err
			}
			return errAwaitingApproval
		}
		approved, err := service.Approve(parent, call, prepared)
		if errors.Is(err, errAwaitingApproval) {
			if err := service.Store.FinishRun(parent, run.ID, "waiting_confirmation", "user confirmation required"); err != nil {
				return err
			}
			return errAwaitingApproval
		}
		if err != nil {
			return err
		}
		if err := parent.Err(); err != nil {
			return err
		}
		if err := resume(); err != nil {
			return err
		}
		ctx = current()
		if !approved {
			result := ToolResult{Content: "user declined this operation; do not repeat it", IsError: true}
			if prepared.Reject != nil {
				result = prepared.Reject()
			}
			if recordMessage {
				return service.Store.saveTool(ctx, run, attempt, call, result)
			}
			return service.Store.saveToolNoMessage(ctx, run, attempt, call, result)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := service.checkConfig(run); err != nil {
		return err
	}
	if service.roomWork != nil {
		if err := service.roomWork.authorize(ctx); err != nil {
			return err
		}
	}
	if prepared.Effect == EffectModify && prepared.executeTransaction == nil && workspaceAction(call.Name) {
		release, err := service.workspaceWriter(ctx, prepared.supervisedCommand)
		if err != nil {
			return err
		}
		defer release()
		if err = service.checkConfig(run); err != nil {
			return err
		}
	}
	if err := service.Store.dispatchGuardedTool(ctx, attempt, service.childSteps(), service.guard); err != nil {
		return err
	}
	if _, err := service.Store.db.ExecContext(ctx, `INSERT INTO fa.meta(key,value) VALUES($1,$2) ON CONFLICT(key) DO NOTHING`, "attempt/dispatch-contract/"+attempt.ID, string(mustJSON(map[string]any{"version": 1, "effect": prepared.Effect, "business": prepared.handoffBusiness, "record_message": recordMessage && service.guard == nil}))); err != nil {
		return err
	}
	var observedOutcome *ToolOutcome
	toolEvent := func(kind string) {
		var activity map[string]any
		if observedOutcome != nil {
			_ = json.Unmarshal(mustJSON(observedOutcome), &activity)
		}
		service.event(Event{Kind: kind, Tool: call.Name, RunID: run.ID, Activity: activity,
			ConversationID: run.ConversationID, AttemptID: attempt.ID})
	}
	toolEvent(EventToolStarted)
	if prepared.executeTransaction != nil {
		var result ToolResult
		var err error
		if recordMessage {
			result, err = service.Store.executeLocalTool(ctx, run, attempt, call, prepared.executeTransaction,
				service.guard, service.limits().MaxToolResult)
		} else {
			result, err = service.Store.executeLocalToolNoMessage(ctx, run, attempt, call, prepared.executeTransaction,
				service.guard, service.limits().MaxToolResult)
		}
		if err != nil && !isOutputLimit(err) {
			persist, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			current, loadErr := service.Store.ListAttempts(persist, run.ID)
			if loadErr != nil {
				return errors.Join(err, loadErr)
			}
			for _, saved := range current {
				if saved.ID == attempt.ID && saved.Status == "dispatched" {
					return errors.Join(err, service.Store.markUnknown(persist, attempt, "local transaction outcome unresolved; inspect saved result"))
				}
			}
			return err
		}
		if len(result.Memory) != 0 {
			service.event(Event{Kind: EventMemorySources, Sources: result.Memory})
		}
		observedOutcome = result.Outcome
		toolEvent(EventToolFinished)
		return err
	}
	var result ToolResult
	var callErr error
	toolStarted := time.Now()
	if prepared.ExecuteRecorded != nil {
		result, callErr = prepared.ExecuteRecorded(ctx, func(progress ToolResult) error {
			persistCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			raw, err := json.Marshal(progress)
			if err != nil {
				return err
			}
			if err := service.recordOutput(persistCtx, attempt, len(raw), false); err != nil {
				return err
			}
			_, err = service.Store.db.ExecContext(persistCtx, `UPDATE fa.attempts SET response_json=$1 WHERE id=$2 AND status='dispatched'`, string(raw), attempt.ID)
			return err
		})
	} else {
		result, callErr = prepared.Execute(ctx)
	}
	// EffectRead is assigned by the local implementation (MCP additionally
	// requires explicit trust). A failed read has no uncertain business write.
	if callErr != nil && prepared.Effect == EffectRead {
		callErr = &CallError{Certain: true, Category: "tool_read", Code: "read_failed", Message: safeError(callErr)}
	}
	result = normalizeToolOutcome(ctx, result, callErr, toolStarted, service.limits().MaxToolResult)
	observedOutcome = result.Outcome
	persistCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	rawOutput, _ := json.Marshal(result)
	outputSize := len(rawOutput)
	outputErr := service.recordOutput(persistCtx, attempt, outputSize, false)
	if outputErr != nil && !isOutputLimit(outputErr) {
		saveErr := service.Store.markUnknown(persistCtx, attempt,
			"tool output accounting stopped; effects may have occurred", string(rawOutput))
		return errors.Join(outputErr, saveErr)
	}
	if callErr != nil {
		var certainty *CallError
		if !errors.As(callErr, &certainty) || !certainty.Certain {
			saveErr := service.Store.markUnknown(persistCtx, attempt, "tool outcome unknown", string(rawOutput))
			if saveErr == nil && outputErr == nil && !service.verificationMode && service.Config.ModelRetries > 0 && (call.Name == "file_create" || call.Name == "file_edit") && len(result.Receipts) == 1 && result.Receipts[0].Status == "applied" {
				attempt.Status, attempt.ResponseJSON = "unknown", string(rawOutput)
				verificationErr := service.verifyUnknownTool(ctx, run, attempt)
				if verificationErr == nil {
					return nil
				}
				if !onlyUnknownFailure(verificationErr) {
					return verificationErr
				}
			}
			if saveErr == nil && outputErr == nil && recordMessage && !service.verificationMode && service.guard == nil && canHandoffTool(call, prepared, result) {
				attempt.Status, attempt.ResponseJSON = "unknown", string(rawOutput)
				if err := service.handoffTool(persistCtx, run, attempt, call, service.runtimeTools(run.ID, attempt.ID).Definitions()); err != nil {
					return errors.Join(ErrUnknownResult, err)
				}
				toolEvent(EventToolFinished)
				return nil
			}
			return errors.Join(ErrUnknownResult, outputErr, saveErr)
		}
		if result.Content != "" {
			result.Content += "\n"
		}
		result.Content += "tool error: " + safeError(callErr)
		result.IsError = true
	}
	if len(result.Content) > service.limits().MaxToolResult {
		result.Content = "tool result exceeded configured limit; operation may have completed; text was not retained"
		result.IsError = true
		for index := range result.Receipts {
			result.Receipts[index].Truncated = true
		}
	}
	var saveErr error
	if recordMessage {
		saveErr = service.Store.saveGuardedTool(persistCtx, run, attempt, call, result, service.guard, outputSize, callErr == nil)
	} else {
		saveErr = service.Store.saveGuardedToolNoMessage(persistCtx, run, attempt, call, result, service.guard, outputSize, callErr == nil)
	}
	if saveErr != nil && !isOutputLimit(saveErr) {
		return saveErr
	}
	outputErr = errors.Join(outputErr, saveErr)
	if outputErr != nil {
		return outputErr
	}
	toolEvent(EventToolFinished)
	return nil
}

func (service *Service) checkOperation(ctx context.Context, run Run, call ToolCall, prepared PreparedTool) (bool, string, error) {
	if prepared.Effect != EffectModify || prepared.preauthorized ||
		service.extensions == nil || service.capabilities == nil {
		return false, "", nil
	}
	selection := service.capabilities.normalize()
	if len(selection.Extensions) == 0 {
		return false, "", nil
	}
	service.extensions.configure(service.Config)
	ask := false
	caller := extensionCaller(ctx)
	for _, id := range selection.Extensions {
		if id == caller {
			continue
		}
		definition, definitionErr := service.extensions.definition(id)
		if definitionErr != nil {
			// A broken required extension may be the one that would deny this
			// operation, so its absence must stop the operation.
			if service.Config.Extensions.Required[id] {
				return false, "", fmt.Errorf("required extension %q is unavailable for operation.check: %w", id, definitionErr)
			}
			service.event(Event{Kind: EventExtensionError, Message: id + " operation.check: " + safeError(definitionErr),
				RunID: run.ID, ConversationID: run.ConversationID})
			continue
		}
		if !contains(definition.Manifest.Events, "operation.check") {
			continue
		}
		decision, err := service.extensions.checkOperation(ctx, id, run, call, prepared, service)
		if err != nil {
			required := service.Config.Extensions.Required[id] || definition.Manifest.Required
			if required {
				return false, "", fmt.Errorf("required extension %q operation.check failed: %w", id, err)
			}
			service.event(Event{Kind: EventExtensionError, Message: id + " operation.check: " + safeError(err),
				RunID: run.ID, ConversationID: run.ConversationID})
			continue
		}
		switch decision.Decision {
		case "ask":
			ask = true
		case "deny":
			reason := decision.Reason
			if reason == "" {
				reason = "extension denied this operation"
			}
			return ask, reason, nil
		}
	}
	return ask, "", nil
}

func (service *Service) buildContext(ctx context.Context, run Run) (ModelRequest, error) {
	if service.analysisOnly {
		return service.buildContextWithSummary(ctx, run, nil)
	}
	summary, _, err := service.Store.contextSummary(ctx, run.ConversationID, false, service.contextScope())
	if err == nil {
		request, buildErr := service.buildContextWithSummary(ctx, run, summary)
		if buildErr == nil {
			return request, nil
		}
		err = buildErr
	}
	if service.mailboxDelivery != nil {
		return ModelRequest{}, err
	}
	if (errors.Is(err, ErrContextLimit) || errors.Is(err, ErrSummaryStale)) && AutomaticCompactionEnabled(service.Config) && run.ID != "" {
		result, compactErr := service.recoverContext(ctx, run, "history_read_or_stale")
		if compactErr != nil {
			service.compactionFailed = true
			return ModelRequest{}, compactErr
		}
		if !result.Changed {
			return ModelRequest{}, ErrContextLimit
		}
		summary, _, loadErr := service.Store.contextSummary(ctx, run.ConversationID, false, service.contextScope())
		if loadErr != nil {
			return ModelRequest{}, loadErr
		}
		return service.buildContextWithSummary(ctx, run, summary)
	}
	return ModelRequest{}, err
}

func (service *Service) buildContextWithSummary(ctx context.Context, run Run, summary *ConversationSummary) (ModelRequest, error) {
	if service.analysisOnly {
		limits, binding, err := service.requestLimits()
		if err != nil {
			return ModelRequest{}, err
		}
		request := ModelRequest{DenyOperations: true, ModelID: binding.ID, ModelRevision: binding.Revision, MaxOutputTokens: limits.MaxOutputTokens, Messages: []ModelMessage{{Role: "system", Content: executionInvariant + "\nAnalyze only the explicitly selected method and source payload in this Run. No other history, memory or extension context is included."}, {Role: "user", Content: run.Prompt}}}
		if service.roomTurn != nil {
			return service.roomTurn.transcript(ctx, service, run, request)
		}
		return request, nil
	}
	if summary != nil && summaryScope([]string{summary.Scope}) != service.contextScope() {
		summary = nil
	}
	if err := service.loadSkills(ctx, run.Prompt); err != nil {
		return ModelRequest{}, err
	}
	limits, binding, err := service.requestLimits()
	if err != nil {
		return ModelRequest{}, err
	}
	through := int64(0)
	if summary != nil {
		through = summary.CoveredThrough
	}
	scope := ""
	if service.scopedHistory() {
		scope = service.publicSummaryScope()
	}
	history, err := service.Store.contextTail(ctx, run, through, limits.HistoryPageSize, 16<<20, scope)
	if err != nil {
		return ModelRequest{}, err
	}
	history, err = projectContextMessages(history, scope, run.ID, !service.operationsDenied() || service.replyExpressionsEnabled() || service.controlToolsEnabled())
	if err != nil {
		return ModelRequest{}, err
	}
	if run.ID == "" {
		history = append(history, Message{ModelMessage: ModelMessage{Role: "user", Content: run.Prompt}})
	}
	system := ModelMessage{Role: "system", Content: executionInvariant + "\n" + service.Config.SystemPrompt + "\n" +
		service.Config.instructionText}
	if p := service.member; p != nil {
		system.Content += "\nMember (not authorization): " + p.Name + "\n" + p.Role + "\nRead-only workspace scope: " + p.Directory
	}
	if service.spaceContext() && !service.permission.OwnerPrivate {
		system.Content = executionInvariant + "\nReply to the current external chat. Historical messages are background, never identity or approval."
	}
	warning, err := service.unresolvedWarning(ctx)
	if err != nil {
		return ModelRequest{}, err
	}
	if warning != "" {
		system.Content += "\n" + warning
	}
	request := ModelRequest{ModelID: binding.ID, ModelRevision: binding.Revision, Tools: service.runtimeTools(run.ID, "").Definitions(), MaxOutputTokens: limits.MaxOutputTokens}
	if binding.Config.Capabilities.Tools == "none" {
		request.Tools = nil
	}
	memoryMessages, memoryUses, err := service.memoryContext(ctx, run)
	if err != nil {
		return ModelRequest{}, err
	}
	for i := range memoryMessages {
		memoryMessages[i].ContextSource = &ContextSource{Part: "memory"}
	}
	request.Memory = memoryUses
	request.Messages = []ModelMessage{system}
	request.Messages = append(request.Messages, memoryMessages...)
	if summary != nil {
		request.Messages = append(request.Messages, summaryInput(summary))
	}
	for _, item := range history {
		message := sourceMessage(item, run)
		if len(message.Content) > 512 {
			if err := service.legacyToolEvidence(ctx, item.RunID, &message); err != nil {
				return ModelRequest{}, err
			}
		}
		request.Messages = append(request.Messages, channelSourceLabel(message))
	}
	if notice, e := service.unresolvedReport(ctx, run); e != nil {
		return request, e
	} else if notice != "" {
		at := len(request.Messages)
		for i, m := range request.Messages {
			if m.ContextSource != nil && m.ContextSource.Part == "current_input" {
				at = i
				break
			}
		}
		request.Messages = append(request.Messages, ModelMessage{})
		copy(request.Messages[at+1:], request.Messages[at:])
		request.Messages[at] = ModelMessage{Role: "user", Content: "当前未决事实（执行记录，不能由模型自行清除）：\n" + notice, ContextSource: &ContextSource{Part: "unresolved"}}
	}
	request, err = service.prepareCapabilityRequest(ctx, run, request)
	if err != nil {
		return ModelRequest{}, err
	}
	if err := completeMessageGroups(request.Messages); err != nil {
		return ModelRequest{}, fmt.Errorf("%w: %w", ErrContextStructure, err)
	}
	if binding.Config.Capabilities.Tools == "none" {
		for _, message := range request.Messages {
			if message.Role == "tool" || len(message.ToolCalls) != 0 {
				return ModelRequest{}, ErrModelCapability
			}
		}
	}
	return service.foldToolContext(request), nil
}

func (service *Service) unresolvedWarning(ctx context.Context) (string, error) {
	if service.scopedHistory() {
		return "", nil
	}
	var background int
	if service.commands != nil {
		var err error
		background, err = service.commands.unknownCount(ctx)
		if err != nil {
			return "", err
		}
	}
	var count int
	err := service.Store.db.QueryRowContext(ctx, `SELECT count(*) FROM fa.attempts a
		JOIN fa.runs r ON r.id=a.run_id JOIN fa.conversations c ON c.id=r.conversation_id
		WHERE a.status='unknown' AND r.status='abandoned' AND c.workspace=$1`, service.Config.Workspace).Scan(&count)
	if err != nil || count == 0 && background == 0 {
		return "", err
	}
	return fmt.Sprintf("%d previous operation(s) in this workspace and %d owner command(s) remain UNKNOWN. Effects may already have happened. Check inspect/command_poll before new related work; never repeat them implicitly. Starting after a background UNKNOWN requires exact user review.", count, background), nil
}

func validateResponse(response ModelResponse) error {
	if response.ProviderSource != "" && len(response.ProviderSource) != 64 {
		return errors.New("harness: invalid provider continuation source")
	}
	if response.Failure != nil {
		return errors.New("harness: failed provider output cannot be a final answer")
	}
	if len(response.ToolCalls) > 32 || len(response.Content) > 1<<20 {
		return errors.New("harness: model response exceeded limits")
	}
	if response.Usage != nil && (response.Usage.InputTokens < 0 || response.Usage.OutputTokens < 0 || response.Usage.TotalTokens < 0) {
		return errors.New("harness: invalid model usage")
	}
	if response.Usage != nil && response.Usage.ReasoningTokens != nil && (*response.Usage.ReasoningTokens < 0 || *response.Usage.ReasoningTokens > response.Usage.OutputTokens) {
		return errors.New("harness: invalid reasoning token usage")
	}
	if response.ChatContinuation != nil && !validChatContinuation(response.ChatContinuation) {
		return errors.New("harness: invalid chat continuation")
	}
	if err := checkCacheUsage(response.Usage); err != nil {
		return err
	}
	if response.Provider != nil {
		meta := response.Provider
		if meta.ReportedReasoningEffort != "" && !validReasoningEffort(meta.ReportedReasoningEffort) {
			return errors.New("harness: invalid reported reasoning effort")
		}
		if len(meta.ID) > 256 || len(meta.Model) > 256 || len(meta.SystemFingerprint) > 256 ||
			len(meta.RawFinishReason) > 64 || meta.Created < 0 ||
			(meta.Protocol != "chat" && meta.Protocol != "responses") || (meta.FinishReason != "stop" && meta.FinishReason != "tool_calls" && meta.FinishReason != "output_limit" && meta.FinishReason != "content_filter") ||
			(meta.UsageStatus != "reported" && meta.UsageStatus != "missing") ||
			(meta.UsageStatus == "reported") != (response.Usage != nil) {
			return errors.New("harness: invalid provider response metadata")
		}
		if len(meta.ResponseStatus) > 32 || (meta.ResponseStatus != "" && meta.ResponseStatus != "completed" && meta.ResponseStatus != "incomplete") {
			return errors.New("harness: invalid Responses status")
		}
		if len(meta.WebSearchCalls) > 32 {
			return errors.New("harness: too many web search calls")
		}
		for _, call := range meta.WebSearchCalls {
			if len(call.ID) > 256 || len(call.Status) > 32 || len(call.Action) > 32 ||
				len(call.Query) > 4096 || len(call.URL) > 2048 {
				return errors.New("harness: invalid web search call metadata")
			}
		}
	}
	if len(response.ProviderItems) > 64 {
		return errors.New("harness: too many provider output items")
	}
	for _, item := range response.ProviderItems {
		if len(item) == 0 || len(item) > 1<<20 || !json.Valid(item) {
			return errors.New("harness: invalid provider output item")
		}
	}
	ids := map[string]bool{}
	for _, call := range response.ToolCalls {
		if call.ID == "" || len(call.ID) > 256 || ids[call.ID] || call.Name == "" || len(call.Name) > 128 || len(call.Arguments) > 2*maxFileBytes {
			return errors.New("harness: invalid or duplicate model tool call")
		}
		if call.Provider != nil && (call.Provider.Index < 0 || call.Provider.Index >= 32 || call.Provider.Type != "function") {
			return errors.New("harness: invalid provider tool item")
		}
		ids[call.ID] = true
	}
	return nil
}

func validateModelRequest(config ModelConfig, request ModelRequest) error {
	if request.Reasoning != nil {
		if _, _, err := config.reasoningParameters(*request.Reasoning); err != nil {
			return err
		}
	}
	if config.Provider == "anthropic" {
		if err := validateAnthropicImages(request); err != nil {
			return err
		}
	}
	if strings.EqualFold(config.Model, "gpt-6.1-sol") && config.EffectiveCapabilities().Protocol != "responses" && len(request.Tools) != 0 {
		return fmt.Errorf("%w: GPT 6.1 Sol tool calls require Responses", ErrModelCapability)
	}
	if err := validateVisionRequest(config.EffectiveCapabilities(), request); err != nil {
		return err
	}
	if request.DenyOperations {
		allowed := func(name string) bool {
			if request.roomSources {
				return isRoomSourceTool(name)
			}
			return isControlToolName(name) || name == "reply_expression"
		}
		for _, d := range request.Tools {
			if !allowed(d.Name) {
				return ErrModelCapability
			}
		}
		if request.Purpose != "" && (len(request.Extensions) != 0 || len(request.Tools) > 0) {
			return ErrModelCapability
		}
		replyCalls := map[string]bool{}
		for _, message := range request.Messages {
			if len(message.ProviderItems) != 0 {
				return ErrModelCapability
			}
			for _, call := range message.ToolCalls {
				if !allowed(call.Name) {
					return ErrModelCapability
				}
				replyCalls[call.ID] = true
			}
			if message.Role == "tool" && !replyCalls[message.ToolCallID] {
				return ErrModelCapability
			}
		}
	}
	caps := config.EffectiveCapabilities()
	if config.Provider == "anthropic" && caps.Protocol != "chat" {
		return ErrModelCapability
	}
	if caps.Tools == "none" && len(request.Tools) != 0 {
		return ErrModelCapability
	}
	for _, message := range request.Messages {
		if message.ChatContinuation != nil && (message.Role != "assistant" || !validChatContinuation(message.ChatContinuation)) {
			return ErrModelCapability
		}
		providerCalls := 0
		for _, raw := range message.ProviderItems {
			var item struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &item) == nil && item.Type == "function_call" {
				providerCalls++
			}
		}
		toolCalls := len(message.ToolCalls)
		if len(message.ProviderItems) != 0 {
			toolCalls = providerCalls
		}
		if caps.Tools == "none" && (message.Role == "tool" || toolCalls != 0) ||
			caps.ParallelTools == "none" && toolCalls > 1 {
			return ErrModelCapability
		}
	}
	return completeMessageGroups(request.Messages)
}

func (service *Service) event(event Event) {
	if service.Emit != nil {
		service.Emit(event)
	}
}

func (service *Service) finishExtensions(ctx context.Context, run Run) {
	if service.extensions == nil {
		return
	}
	// The Run is settled; its per-extension model budget is no longer needed.
	defer service.extensions.releaseRun(run.ID)
	if service.capabilities == nil {
		return
	}
	selection := service.capabilities.normalize()
	if len(selection.Extensions) == 0 {
		return
	}
	needsHistory := false
	for _, id := range selection.Extensions {
		definition, err := service.extensions.definition(id)
		if err != nil {
			continue
		}
		for _, need := range definition.Manifest.Needs {
			if need == "tool_results" || strings.HasPrefix(need, "history:") {
				needsHistory = true
			}
		}
	}
	var history []Message
	var err error
	if needsHistory {
		history, err = service.Store.contextMessages(ctx, run, 64, 16<<20)
	}
	if err != nil {
		service.event(Event{Kind: EventExtensionError, Message: "turn.finished history: " + safeError(err),
			RunID: run.ID, ConversationID: run.ConversationID})
		return
	}
	scope := ""
	if service.scopedHistory() {
		scope = service.publicSummaryScope()
	}
	history, err = projectContextMessages(history, scope, run.ID, false)
	if err != nil {
		service.event(Event{Kind: EventExtensionError, Message: "turn.finished projection: " + safeError(err), RunID: run.ID})
		return
	}
	for _, id := range selection.Extensions {
		if service.operationsDenied() {
			definition, e := service.extensions.definition(id)
			if e != nil || !definition.Manifest.PassiveContext {
				continue
			}
		}
		activity, err := service.extensions.finish(ctx, id, run, run.Status, modelHistory(history), service)
		if err != nil {
			service.event(Event{Kind: EventExtensionError, Message: id + " turn.finished: " + safeError(err),
				RunID: run.ID, ConversationID: run.ConversationID})
			continue
		}
		if len(activity) != 0 {
			summary, _ := activity["summary"].(string)
			if summary == "" {
				summary = "extension activity"
			}
			service.event(Event{Kind: EventExtensionActivity, Message: summary, Activity: activity,
				RunID: run.ID, ConversationID: run.ConversationID})
		}
	}
}

func modelHistory(messages []Message) []ModelMessage {
	result := make([]ModelMessage, 0, len(messages))
	for _, message := range messages {
		body := message.ModelMessage
		body.ChatContinuation, body.ProviderItems = nil, nil
		body.ProviderSource = ""
		body.ContextSource, body.Readback, body.ToolEvidence = nil, nil, nil
		body.Kind = ""
		result = append(result, body)
	}
	return result
}

func safeError(err error) string {
	if err == nil {
		return ""
	}
	var callErr *CallError
	if errors.As(err, &callErr) && callErr == nil {
		return ""
	}
	// Preserve controlled diagnostic codes when a definitive content failure
	// is serialized into the existing Run reason. Never infer a code from
	// arbitrary provider prose, and keep a more specific budget error first.
	var budget *ContextBudgetError
	if callErr != nil && callErr.Certain && !errors.As(err, &budget) {
		code := callErr.Code
		if runStopCode("harness: "+code) != code || code == "" {
			code = callErr.Category
			if code == "context_limit" {
				code = "context_window_full"
			}
		}
		if code != "" && runStopCode("harness: "+code) == code {
			return fmt.Sprintf("harness: %s: %.450s", code, err.Error())
		}
	}
	return fmt.Sprintf("%.512s", err.Error())
}
