package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrShotForeign rejects a whole batch: the page listed a shot that this topic no longer has.
var ErrShotForeign = errors.New("частини кадрів уже немає в цій темі, оновіть список")

// SourceID groups the shots cut from one donor video. Uploads share one placeholder address, so
// each file is told apart by its name.
func (sh TopicShot) SourceID() string {
	key := footageKey(sh.SourceURL)
	if key == "" || strings.HasPrefix(sh.SourceURL, "local://") {
		key = "file:" + sh.SourceTitle
	}
	return "from_" + shortHashHex(key, 12)
}

// MarkTopicShots stores one human verdict for all listed shots of a topic, or for none of them.
func (s *Store) MarkTopicShots(ctx context.Context, topicID string, ids []string, clean bool) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, id := range ids {
			if err := topicOwnsShot(ctx, conn, topicID, id); err != nil {
				return err
			}
			if err := markShot(ctx, conn, id, clean); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteTopicShots removes the listed shots in one transaction. Shots held by a draft or a montage
// stay and are reported. The caller prunes the files, which clones in other topics may still use.
func (s *Store) DeleteTopicShots(ctx context.Context, topicID string, ids []string) (gone []TopicShot, busy []string, err error) {
	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		gone, busy = nil, nil
		for _, id := range ids {
			if err := topicOwnsShot(ctx, conn, topicID, id); err != nil {
				return err
			}
			sh, err := deleteShot(ctx, conn, id)
			if errors.Is(err, ErrShotInUse) {
				busy = append(busy, id)
				continue
			}
			if err != nil {
				return err
			}
			gone = append(gone, sh)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return gone, busy, nil
}

func topicOwnsShot(ctx context.Context, conn *sql.Conn, topicID, id string) error {
	var one int
	err := conn.QueryRowContext(ctx, "SELECT 1 FROM topic_shots WHERE id=? AND topic_id=?", id, topicID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrShotForeign
	}
	return err
}
