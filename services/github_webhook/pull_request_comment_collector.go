package github_webhook

import (
	"sync"
	"time"
)

type pendingPullRequestComments struct {
	formattedComments []string
	collectionTimer   *time.Timer
	commentsCollected func(formattedComments []string)
	// collectionNumber changes with each comment, and a timer with an older number does nothing.
	collectionNumber int
}

// pullRequestCommentCollector hands over the comments of a pull request together, when no new comment came for pullRequestCommentCollectionWait.
type pullRequestCommentCollector struct {
	pullRequestCommentCollectionWait time.Duration
	pendingCommentsMutex             sync.Mutex
	pendingCommentsByPullRequestUuid map[string]*pendingPullRequestComments
}

func newPullRequestCommentCollector(pullRequestCommentCollectionWait time.Duration) *pullRequestCommentCollector {
	return &pullRequestCommentCollector{
		pullRequestCommentCollectionWait: pullRequestCommentCollectionWait,
		pendingCommentsByPullRequestUuid: map[string]*pendingPullRequestComments{},
	}
}

// addComment starts the wait again. commentsCollected of the last comment receives all comments.
func (commentCollector *pullRequestCommentCollector) addComment(pullRequestUuid string, formattedComment string, commentsCollected func(formattedComments []string)) {
	commentCollector.pendingCommentsMutex.Lock()
	defer commentCollector.pendingCommentsMutex.Unlock()

	pendingComments, found := commentCollector.pendingCommentsByPullRequestUuid[pullRequestUuid]
	if !found {
		pendingComments = &pendingPullRequestComments{}
		commentCollector.pendingCommentsByPullRequestUuid[pullRequestUuid] = pendingComments
	}

	if pendingComments.collectionTimer != nil {
		pendingComments.collectionTimer.Stop()
	}

	pendingComments.formattedComments = append(pendingComments.formattedComments, formattedComment)
	pendingComments.commentsCollected = commentsCollected
	pendingComments.collectionNumber++
	timerCollectionNumber := pendingComments.collectionNumber

	pendingComments.collectionTimer = time.AfterFunc(commentCollector.pullRequestCommentCollectionWait, func() {
		commentCollector.pendingCommentsMutex.Lock()

		if pendingComments.collectionNumber != timerCollectionNumber {
			commentCollector.pendingCommentsMutex.Unlock()
			return
		}

		delete(commentCollector.pendingCommentsByPullRequestUuid, pullRequestUuid)
		commentCollector.pendingCommentsMutex.Unlock()

		commentsCollected(pendingComments.formattedComments)
	})
}

// collectAllCommentsNow hands over the comments of every pull request at once, without the wait.
func (commentCollector *pullRequestCommentCollector) collectAllCommentsNow() {
	commentCollector.pendingCommentsMutex.Lock()
	pendingCommentsByPullRequestUuid := commentCollector.pendingCommentsByPullRequestUuid
	commentCollector.pendingCommentsByPullRequestUuid = map[string]*pendingPullRequestComments{}

	for _, pendingComments := range pendingCommentsByPullRequestUuid {
		pendingComments.collectionTimer.Stop()
		pendingComments.collectionNumber++
	}

	commentCollector.pendingCommentsMutex.Unlock()

	for _, pendingComments := range pendingCommentsByPullRequestUuid {
		pendingComments.commentsCollected(pendingComments.formattedComments)
	}
}
