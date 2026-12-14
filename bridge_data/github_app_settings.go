package bridge_data

import (
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

var GithubAppSettingsByAgentKind = map[agentSessionModel.AgentKindEnum]GithubAppSettings{
	agentSessionModel.ClaudeAgentKindEnum: {
		AppIdSettingName:                  "GITHUB_CLAUDE_APP_ID",
		PrivateKeyPathSettingName:         "GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH",
		DefaultPrivateKeyPathInDataFolder: "github-apps/claude.pem",
	},
	agentSessionModel.CodexAgentKindEnum: {
		AppIdSettingName:                  "GITHUB_CODEX_APP_ID",
		PrivateKeyPathSettingName:         "GITHUB_CODEX_APP_PRIVATE_KEY_PATH",
		DefaultPrivateKeyPathInDataFolder: "github-apps/codex.pem",
	},
}

// GithubAppSettings are the names of the settings that hold the GitHub App of one agent, and the default path of its key file in the data folder.
type GithubAppSettings struct {
	AppIdSettingName                  string
	PrivateKeyPathSettingName         string
	DefaultPrivateKeyPathInDataFolder string
}
