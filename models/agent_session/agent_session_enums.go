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

func (agentKind *AgentKindEnum) UnmarshalParam(param string) error {
	parsedAgentKind := AgentKindEnum(param)
	if _, known := agentKindEnumMap[parsedAgentKind]; !known {
		return fmt.Errorf("unknown agent kind %q", param)
	}

	*agentKind = parsedAgentKind

	return nil
}
