package issue

import (
	"context"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"

	"gorm.io/gorm"
)

type IssueWriteRepoInterface interface {
	WithTx(tx *gorm.DB) IssueWriteRepoInterface
	CreateIssue(ctx context.Context, issue *issueModel.Issue) error
	UpdateIssueDetails(ctx context.Context, issueUuid string, issueIdentifier string, issueTitle string) error
	SetMainAgentSession(ctx context.Context, issueUuid string, agentSessionUuid string) error
	SetIssueWorktree(ctx context.Context, issueUuid string, worktreePath string, branchName string) error
	SetIssueHandoff(ctx context.Context, issueUuid string, handoffAgentKind agentSessionModel.AgentKindEnum, handoffDocument string) error
	ClearIssueHandoff(ctx context.Context, issueUuid string) error
}

type IssueWriteRepo struct {
	database *gorm.DB
}

func NewIssueWriteRepo(database *gorm.DB) *IssueWriteRepo {
	return &IssueWriteRepo{
		database: database,
	}
}

func (issueWriteRepo *IssueWriteRepo) WithTx(tx *gorm.DB) IssueWriteRepoInterface {
	return &IssueWriteRepo{
		database: tx,
	}
}

func (issueWriteRepo *IssueWriteRepo) CreateIssue(ctx context.Context, issue *issueModel.Issue) error {
	return issueWriteRepo.database.WithContext(ctx).Create(issue).Error
}

func (issueWriteRepo *IssueWriteRepo) UpdateIssueDetails(ctx context.Context, issueUuid string, issueIdentifier string, issueTitle string) error {
	return issueWriteRepo.database.WithContext(ctx).
		Model(&issueModel.Issue{}).
		Where("uuid = ?", issueUuid).
		Updates(map[string]any{
			"identifier": issueIdentifier,
			"title":      issueTitle,
		}).Error
}

func (issueWriteRepo *IssueWriteRepo) SetMainAgentSession(ctx context.Context, issueUuid string, agentSessionUuid string) error {
	return issueWriteRepo.database.WithContext(ctx).
		Model(&issueModel.Issue{}).
		Where("uuid = ?", issueUuid).
		Update("main_agent_session_uuid", agentSessionUuid).Error
}

func (issueWriteRepo *IssueWriteRepo) SetIssueWorktree(ctx context.Context, issueUuid string, worktreePath string, branchName string) error {
	return issueWriteRepo.database.WithContext(ctx).
		Model(&issueModel.Issue{}).
		Where("uuid = ?", issueUuid).
		Updates(map[string]any{
			"worktree_path": worktreePath,
			"branch_name":   branchName,
		}).Error
}

func (issueWriteRepo *IssueWriteRepo) SetIssueHandoff(ctx context.Context, issueUuid string, handoffAgentKind agentSessionModel.AgentKindEnum, handoffDocument string) error {
	return issueWriteRepo.database.WithContext(ctx).
		Model(&issueModel.Issue{}).
		Where("uuid = ?", issueUuid).
		Updates(map[string]any{
			"handoff_document":   handoffDocument,
			"handoff_agent_kind": handoffAgentKind,
		}).Error
}

func (issueWriteRepo *IssueWriteRepo) ClearIssueHandoff(ctx context.Context, issueUuid string) error {
	return issueWriteRepo.database.WithContext(ctx).
		Model(&issueModel.Issue{}).
		Where("uuid = ?", issueUuid).
		Updates(map[string]any{
			"handoff_document":   nil,
			"handoff_agent_kind": nil,
		}).Error
}
