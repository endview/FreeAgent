package roomcli

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A receipt belongs to a single explicitly authorized discussion turn.
type SearchReceipt struct {
	Used       bool
	Progress   SearchProgress
	Checkpoint func(SearchProgress) error
}

type SearchProgress struct {
	Partial   string   `json:"partial,omitempty"`
	Sample    string   `json:"sample,omitempty"`
	Completed int      `json:"completed"`
	Failed    int      `json:"failed"`
	Excerpts  []string `json:"excerpts,omitempty"`
}

type Options struct {
	Image    *GeneratedImage `json:"-"`
	Search   *SearchReceipt  `json:"-"`
	Work     bool            `json:"-"`
	Model    string          `json:"model,omitempty"`
	Effort   string          `json:"effort,omitempty"`
	Mode     string          `json:"mode,omitempty"`
	Fallback string          `json:"fallback,omitempty"`
	Budget   int             `json:"budget_usd,omitempty"`
	Tier     string          `json:"tier,omitempty"`
}
type ModelChoice struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"`
}

var optionValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+\[\]-]{0,127}$`)

func (o Options) Valid(kind string) bool {
	if o.Image != nil && (o.Work || o.Search != nil || kind != Antigravity && kind != Codex) {
		return false
	}
	if o.Work && o.Search != nil {
		return false
	}
	for _, v := range []string{o.Model, o.Effort, o.Fallback} {
		if v != "" && (!optionValue.MatchString(v) || strings.Contains(v, "..") || strings.Contains(v, "://")) {
			return false
		}
	}
	if o.Mode != "" && (kind != Antigravity || !slices.Contains([]string{"default", "plan"}, o.Mode)) {
		return false
	}
	if o.Tier != "" && (kind != Codex || !slices.Contains([]string{"fast", "flex"}, o.Tier)) {
		return false
	}
	if (o.Fallback != "" || o.Budget != 0) && kind != Claude {
		return false
	}
	if kind == Claude && (o.Budget < 0 || o.Budget > 100 || o.Effort != "" && !slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, o.Effort)) {
		return false
	}
	return true
}
func (o Options) claudeFlags(args []string) []string {
	for _, v := range [][2]string{{"--model", o.Model}, {"--effort", o.Effort}, {"--fallback-model", o.Fallback}} {
		if v[1] != "" {
			args = append(args, v[0], v[1])
		}
	}
	if o.Budget > 0 {
		args = append(args, "--max-budget-usd", strconv.Itoa(o.Budget))
	}
	return args
}

func (w *wire) codexModels() error {
	var page struct {
		Data []struct {
			ID, Model, DisplayName    string
			SupportedReasoningEfforts []struct{ ReasoningEffort string }
		}
		NextCursor string
	}
	for n := 0; n < 5; n++ {
		params := object{"limit": 50, "includeHidden": false}
		if page.NextCursor != "" {
			params["cursor"] = page.NextCursor
		}
		page.NextCursor = ""
		if err := w.call(30+n, "model/list", params, &page); err != nil {
			return err
		}
		for _, m := range page.Data {
			id := m.Model
			if id == "" {
				id = m.ID
			}
			if !optionValue.MatchString(id) {
				continue
			}
			v := ModelChoice{ID: id, Name: id}
			for _, ef := range m.SupportedReasoningEfforts {
				if optionValue.MatchString(ef.ReasoningEffort) {
					v.Efforts = append(v.Efforts, ef.ReasoningEffort)
				}
			}
			*w.models = append(*w.models, v)
		}
		if page.NextCursor == "" {
			break
		}
	}
	return nil
}

type acpOption struct {
	ID      string
	Options []struct{ Value, Name string }
}
type acpSession struct {
	SessionID     string
	ConfigOptions []acpOption
}

func (s acpSession) choices(key string) []string {
	var result []string
	for _, c := range s.ConfigOptions {
		if c.ID == key {
			for _, v := range c.Options {
				if optionValue.MatchString(v.Value) {
					result = append(result, v.Value)
				}
			}
		}
	}
	return result
}
func (w *wire) configureACP(s acpSession) error {
	for n, kv := range [][2]string{{"model", w.options.Model}, {"thought_level", w.options.Effort}, {"mode", w.options.Mode}} {
		if kv[1] == "" {
			continue
		}
		if !slices.Contains(s.choices(kv[0]), kv[1]) {
			return ErrChanged
		}
		var next acpSession
		if err := w.call(10+n, "session/set_config_option", object{"sessionId": s.SessionID, "configId": kv[0], "value": kv[1]}, &next); err != nil {
			return err
		}
		if len(next.ConfigOptions) > 0 {
			s.ConfigOptions = next.ConfigOptions
		}
	}
	if w.models != nil {
		for _, o := range s.ConfigOptions {
			if o.ID == "model" {
				for _, v := range o.Options {
					if !optionValue.MatchString(v.Value) {
						continue
					}
					name := v.Name
					if name == "" || len(name) > 120 {
						name = v.Value
					}
					*w.models = append(*w.models, ModelChoice{ID: v.Value, Name: name, Efforts: s.choices("thought_level")})
				}
			}
		}
	}
	return nil
}
