// Package notify defines the contracts between the engagement/identity
// services and the mail subsystem without creating import cycles.
package notify

import (
	"context"
	"database/sql"
)

// PendingComment is a short preview attached to verification emails.
type PendingComment struct {
	ID          int64
	Scope       string
	ArticleID   string
	BodyPreview string
}

// CommentMail describes a comment-related notification event.
type CommentMail struct {
	CommentID   int64  // comment that is the subject of the notification
	ParentID    int64  // parent comment id for reply deep-links (0 if none)
	Scope       string // article | guestbook
	ArticleID   string
	Language    string
	ThreadKey   string // stable thread key for per-thread mute/unsubscribe
	BodyPreview string
	AuthorName  string // name of the replier or liker
}

// Mailer is implemented by the mail subsystem and injected into the services.
type Mailer interface {
	QueueVerification(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale, token string, pending *PendingComment) error
	QueueAccountNotice(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale string, granted bool, note string) error
	CancelOptional(ctx context.Context, tx *sql.Tx, visitorID, scope, target string) error
	QueueSubmissionReceived(ctx context.Context, tx *sql.Tx, visitorID string, c CommentMail) error
	QueueModerationApproved(ctx context.Context, tx *sql.Tx, visitorID string, c CommentMail) error
	QueueReply(ctx context.Context, tx *sql.Tx, recipientVisitorID string, c CommentMail, fromOwner bool) error
	QueueCommentLike(ctx context.Context, tx *sql.Tx, recipientVisitorID, likerVisitorID, likerName string, c CommentMail) error
	CancelCommentLike(ctx context.Context, tx *sql.Tx, recipientVisitorID string, commentID int64, likerVisitorID string) error
}
