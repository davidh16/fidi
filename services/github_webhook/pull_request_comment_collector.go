package github_webhook

import (
	"sync"
	"time"
)

// pullRequestCommentCollector hands over the comments of a pull request together, when no new comment came for commentCollectionWait.
type pullRequestCommentCollector struct {
	commentCollectionWait            time.Duration
	pendingCommentsMutex             sync.Mutex
	pendingCommentsByPullRequestUuid map[string]*pendingPullRequestComments
}

type pendingPullRequestComments struct {
	formattedComments []string
	collectionTimer   *time.Timer
	// collectionNumber changes with each comment, so a timer that fired too late does nothing.
	collectionNumber int
}

func newPullRequestCommentCollector(commentCollectionWait time.Duration) *pullRequestCommentCollector {
	return &pullRequestCommentCollector{
		commentCollectionWait:            commentCollectionWait,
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
	pendingComments.collectionNumber++
	timerCollectionNumber := pendingComments.collectionNumber

	pendingComments.collectionTimer = time.AfterFunc(commentCollector.commentCollectionWait, func() {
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
