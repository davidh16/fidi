package agent_session

import (
	"encoding/json"
	"fmt"
)

type AgentKindEnum string

const (
	NoneAgentKindEnum   AgentKindEnum = ""
	ClaudeAgentKindEnum AgentKindEnum = "claude"
	CodexAgentKindEnum  AgentKindEnum = "codex"
)

var agentKindEnumMap = map[AgentKindEnum]struct{}{
	NoneAgentKindEnum:   {},
	ClaudeAgentKindEnum: {},
	CodexAgentKindEnum:  {},
}

var agentKindEnumDisplayNames = map[AgentKindEnum]string{
	NoneAgentKindEnum:   "None",
	ClaudeAgentKindEnum: "Claude",
	CodexAgentKindEnum:  "Codex",
}

func (agentKind AgentKindEnum) String() string {
	return agentKindEnumDisplayNames[agentKind]
}

func (agentKind *AgentKindEnum) UnmarshalJSON(jsonBytes []byte) error {
	var agentKindText string
	if err := json.Unmarshal(jsonBytes, &agentKindText); err != nil {
		return err
	}

	return agentKind.UnmarshalParam(agentKindText)
}

func (agentKind *AgentKindEnum) UnmarshalParam(agentKindText string) error {
	parsedAgentKind := AgentKindEnum(agentKindText)
	_, known := agentKindEnumMap[parsedAgentKind]
	if !known {
		return fmt.Errorf("unknown agent kind %q", agentKindText)
	}

	*agentKind = parsedAgentKind

	return nil
}
