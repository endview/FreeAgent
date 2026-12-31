package chatui

import (
	"encoding/json"
	"github.com/endview/freeagent/internal/harness"
	"os"
	"testing"
)

// Run with -v to export one row per controlled operation, plus dedicated
// fields. Read is a human entry; only the chat projection reaches a model.
func TestAdminPermissionMatrix(t *testing.T) {
	raw, err := os.ReadFile("frontend/settings-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct{ Groups []settingsContractGroup }
	if err = json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	catalog := map[string]harness.ControlCatalogEntry{}
	for _, entry := range harness.ControlOperationCatalog() {
		catalog[entry.Kind] = entry
	}
	for _, g := range spec.Groups {
		ops := g.Operations
		if len(ops) == 0 {
			ops = []string{""}
		}
		for _, op := range ops {
			entry, found := catalog[op]
			if op != "" && !found {
				t.Fatalf("%s has no catalog record", op)
			}
			r := harness.SettingsEntryRules(op)
			if r.TelegramPropose && (!entry.ModelProposable || op == "") {
				t.Fatalf("%s cannot be delegated", op)
			}
			if op != "" {
				delete(catalog, op)
			}
			private := map[string]string{}
			for _, src := range []string{"telegram", "lark", "weixin", "qq"} {
				private[src] = r.PrivateChatDecision(src)
			}
			row := map[string]any{"group": g.ID, "operation": op, "fields": g.Fields, "dedicated": g.Extras, "human_read": g.Read, "human_entry": g.Entry, "scope": g.Scope, "revision": g.Revision, "effect": g.Effect, "private_admin": private, "model_can_propose": entry.ModelProposable, "rollback": entry.Reversible, "risk": entry.Risk, "why": g.Why}
			b, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("matrix: %s", b)
		}
	}
	if len(catalog) != 0 {
		t.Fatal("missing operations", catalog)
	}
}
