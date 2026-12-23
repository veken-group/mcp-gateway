package security

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"cel.dev/cel-go/cel"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

type EvalInput struct {
	Principal        *Principal
	EntryScope       string
	EntryType        string
	EntrySlug        string
	ToolName         string
	UpstreamToolName string
	Namespace        string
	ServerID         uint
	ReadOnly         bool
	Destructive      bool
	Action           string
}

type PolicyEngine struct {
	env      *cel.Env
	mu       sync.RWMutex
	programs map[string]cel.Program
}

func NewPolicyEngine() *PolicyEngine {
	env, err := cel.NewEnv(
		cel.Variable("principal", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("entry", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("tool", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("action", cel.StringType),
	)
	if err != nil {
		panic(fmt.Sprintf("init CEL env: %v", err))
	}
	return &PolicyEngine{env: env, programs: map[string]cel.Program{}}
}

func (e *PolicyEngine) compile(expression string) (cel.Program, error) {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return nil, fmt.Errorf("CEL 表达式不能为空")
	}
	e.mu.RLock()
	prog, ok := e.programs[expression]
	e.mu.RUnlock()
	if ok {
		return prog, nil
	}

	ast, iss := e.env.Compile(expression)
	if iss.Err() != nil {
		return nil, fmt.Errorf("CEL 表达式语法错误: %w", iss.Err())
	}
	if ast.OutputType() != cel.BoolType {
		return nil, fmt.Errorf("CEL 表达式必须返回布尔值（bool）")
	}
	prog, err := e.env.Program(ast)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.programs[expression] = prog
	e.mu.Unlock()
	return prog, nil
}

func (e *PolicyEngine) ValidateExpression(expression string) error {
	_, err := e.compile(expression)
	return err
}

func (e *PolicyEngine) Evaluate(policies []model.AccessPolicy, in EvalInput) (allowed bool, reason string, err error) {
	if len(policies) == 0 {
		return true, "", nil
	}
	applicable := make([]model.AccessPolicy, 0, len(policies))
	for _, p := range policies {
		if !p.Enabled {
			continue
		}
		if p.Scope != "" && p.Scope != in.EntryScope {
			continue
		}
		applicable = append(applicable, p)
	}
	if len(applicable) == 0 {
		return true, "", nil
	}
	sort.SliceStable(applicable, func(i, j int) bool {
		if applicable[i].Priority != applicable[j].Priority {
			return applicable[i].Priority > applicable[j].Priority
		}
		return applicable[i].Id < applicable[j].Id
	})

	vars := map[string]any{
		"principal": in.Principal.ToMap(),
		"entry": map[string]any{
			"scope": in.EntryScope,
			"type":  in.EntryType,
			"slug":  in.EntrySlug,
		},
		"tool": map[string]any{
			"name":         in.ToolName,
			"upstreamName": in.UpstreamToolName,
			"namespace":    in.Namespace,
			"serverId":     int64(in.ServerID),
			"readOnly":     in.ReadOnly,
			"destructive":  in.Destructive,
		},
		"action": in.Action,
	}

	hasAllowRule := false
	allowMatched := false
	for _, p := range applicable {
		prog, err := e.compile(p.Expression)
		if err != nil {
			return false, "策略配置异常", err
		}
		out, _, err := prog.Eval(vars)
		if err != nil || out == nil {
			return false, "策略求值失败", fmt.Errorf("CEL evaluation failed for policy %d", p.Id)
		}
		matched, ok := out.Value().(bool)
		if !ok {
			return false, "策略返回值无效", fmt.Errorf("non-boolean CEL result for policy %d", p.Id)
		}
		switch p.Effect {
		case "deny":
			if matched {
				return false, "访问被策略拒绝：" + p.Name, nil
			}
		case "allow":
			hasAllowRule = true
			if matched {
				allowMatched = true
			}
		}
	}
	if hasAllowRule && !allowMatched {
		return false, "未匹配任何允许访问策略", nil
	}
	return true, "", nil
}
