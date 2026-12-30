package harness

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"sync"
	"time"
)

type PeerModelRequest struct {
	Action    string `json:"action"`
	Target    string `json:"target"`
	Source    string `json:"source"`
	Chat      string `json:"conversation_id"`
	Model     string `json:"model"`
	Revision  uint64 `json:"revision"`
	Operation string `json:"operation"`
	Code      string `json:"code"`
}
type PeerModelReport struct {
	Default   string   `json:"default,omitempty"`
	Models    []string `json:"models,omitempty"`
	Preview   string   `json:"preview,omitempty"`
	Operation string   `json:"operation,omitempty"`
	Code      string   `json:"code,omitempty"`
	Applied   bool     `json:"applied,omitempty"`
	Source    string   `json:"source,omitempty"`
	Revision  uint64   `json:"revision"`
}
type modelPermit struct {
	Source   string `json:"source"`
	Revision uint64 `json:"revision"`
}
type boundModelProposal struct {
	modelPermit
	Model   string `json:"model"`
	Chat    string `json:"chat"`
	Expires int64  `json:"expires"`
}

const peerPermitKey = "members/model-permit"

var peerModelLock sync.Mutex

func (t *TaskService) MayManagePeer(ctx context.Context, chat string) error {
	if _, remote := PublicEntryFrom(ctx); remote || chat == "" {
		return ErrPermissionDenied
	}
	db := t.core.Store.db
	id, err := memberForChat(ctx, db, chat)
	if err != nil || id != defaultMember || mailboxConversationLocal(ctx, db, chat) != nil {
		return ErrPermissionDenied
	}
	selected, err := t.SelectedPermission(ctx, chat)
	if err != nil || t.Config().effectiveSpaceMode(selected.Mode) != PermissionFull {
		return ErrPermissionDenied
	}
	return nil
}

// Trusted local UI only. This is deliberately separate from model tools,
// mailbox delivery and the public request adapter.
func (t *TaskService) PeerModel(ctx context.Context, q PeerModelRequest) (out PeerModelReport, err error) {
	if _, remote := PublicEntryFrom(ctx); remote || q.Target != t.CoreID() {
		return out, ErrPermissionDenied
	}
	peerModelLock.Lock()
	defer peerModelLock.Unlock()
	db := t.core.Store.db
	var grant modelPermit
	if err = metaRead(ctx, db, peerPermitKey, &grant); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.Revision = grant.Revision

	switch q.Action {
	case "permission":
		out.Source = grant.Source
		return out, nil
	case "grant":
		if q.Revision != grant.Revision || q.Source == q.Target {
			return out, ErrControlStaleRevision
		}
		grant = modelPermit{q.Source, grant.Revision + 1}
		if err = metaWrite(ctx, db, peerPermitKey, grant); err != nil {
			return out, err
		}
		out.Source, out.Revision = grant.Source, grant.Revision
		return out, nil
	}
	if grant.Source == "" || q.Source != grant.Source || q.Chat == "" {
		return out, ErrPermissionDenied
	}
	config := t.core.currentConfig()
	out.Default = config.DefaultModel
	if q.Action == "models" {
		for id := range config.Models {
			out.Models = append(out.Models, id)
		}
		sort.Strings(out.Models)
		return out, nil
	}
	if grant.Revision != q.Revision {
		return out, ErrControlStaleRevision
	}
	if _, ok := config.Models[q.Model]; !ok {
		return out, ErrModelCapability
	}
	control, err := t.Control()
	if err != nil {
		return out, err
	}
	principal := "local-peer:" + q.Source
	const prefix = "members/peer-operation/"
	if q.Action == "plan" {
		op, e := control.PlanControlChange(ctx, ControlPlanRequest{Authorization: ControlUserDirect, Kind: ControlSetDefaultModel, Arguments: mustJSON(map[string]string{"model_id": q.Model})})
		if e != nil {
			return out, e
		}
		card, e := control.RenderConfirmation(ctx, op.ID, "", principal)
		if e != nil {
			return out, e
		}
		out.Operation, out.Preview, out.Code = op.ID, card.Preview, card.Code
		return out, metaWrite(ctx, db, prefix+op.ID, boundModelProposal{grant, q.Model, q.Chat, time.Now().Add(5 * time.Minute).Unix()})
	}
	if q.Action != "confirm" || q.Operation == "" || q.Code == "" {
		return out, ErrRequestKey
	}
	var bound boundModelProposal
	if err = metaRead(ctx, db, prefix+q.Operation, &bound); err != nil {
		return out, err
	}
	if bound.modelPermit != grant || bound.Chat != q.Chat || bound.Model != q.Model || bound.Expires <= time.Now().Unix() {
		return out, ErrPermissionDenied
	}

	capability, err := control.IssueInteractiveCapability(ctx, "", principal)
	if err != nil {
		return out, err
	}
	result, err := control.ConfirmControlChange(ctx, q.Operation, ControlAuthorization{Source: ControlUserDirect, Capability: capability, Principal: principal, Code: q.Code})
	if err != nil {
		return out, err
	}
	out.Default = t.core.currentConfig().DefaultModel
	out.Applied = result.Applied && out.Default == q.Model
	if !out.Applied {
		return out, ErrConfigChanged
	}
	return out, nil
}
