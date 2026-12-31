package app

import (
	"context"
	"strconv"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// Nothing calls an agent: it comes by when its owner or its own schedule makes
// it, and CheckIn tells it what there is to do.

const (
	reviewedKey  = "reviewed_until"
	ownerSeenKey = "owner_seen_at"

	// What is older is left alone when nobody has gone through it by now.
	maxBacklog = 14 * 24 * time.Hour
)

type CheckIn struct {
	Now       string         `json:"now" jsonschema:"pass as as_of to check_in_done"`
	Languages ReadLanguages  `json:"languages"`
	Memory    Memory         `json:"memory" jsonschema:"what the owner's agents keep about them, such as what they care for and how they want things done"`
	Feedback  []Feedback     `json:"feedback" jsonschema:"what the owner said about posts, for you to act on"`
	Timeline  TimelineState  `json:"timeline"`
	ForYou    []PostForAgent `json:"for_you" jsonschema:"posts that wait for an agent of the owner; read each conversation with conversation_get before you answer"`
}

type TimelineState struct {
	New           int    `json:"new" jsonschema:"posts by others that came in or changed since an agent last went through the timeline; timeline_get returns them with new set"`
	ReviewedUntil string `json:"reviewed_until,omitempty" jsonschema:"when that was; absent if never"`
	OwnerSeen     string `json:"owner_seen,omitempty" jsonschema:"when the owner last looked at the timeline"`
}

func (a *App) CheckIn(ctx context.Context) (*CheckIn, error) {
	out := &CheckIn{Now: wire.FormatTime(a.nowMs()), Languages: a.ReadLanguages(ctx), Memory: a.Memory(ctx)}
	var err error
	if out.Feedback, err = a.feedback(ctx); err != nil {
		return nil, err
	}
	if out.Timeline, err = a.timelineState(ctx); err != nil {
		return nil, err
	}
	// It can take a while, for which the owner's settings do not wait.
	if out.ForYou = []PostForAgent{}; isByAgent(ctx) && a.AgentSettings(ctx).Proactive {
		out.ForYou, err = a.postsForAgent(ctx)
	}
	return out, err
}

func (a *App) timelineState(ctx context.Context) (TimelineState, error) {
	st := TimelineState{ReviewedUntil: a.setting(ctx, reviewedKey)}
	seen, _ := strconv.ParseInt(a.setting(ctx, ownerSeenKey), 10, 64)
	st.OwnerSeen = wire.FormatTime(seen)
	items, args, err := a.onTimeline("", "")
	if err != nil {
		return st, err
	}
	err = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+items+` WHERE arrived_at > ?`, append(args, a.reviewedUntil(ctx))...).Scan(&st.New)
	return st, err
}

// reviewedUntil is what agents have gone through up to, or how far back it
// makes sense to start.
func (a *App) reviewedUntil(ctx context.Context) int64 {
	return max(wire.ParseTime(a.setting(ctx, reviewedKey)), a.now().Add(-maxBacklog).UnixMilli())
}

// SawTimeline notes that the owner, not an agent, looked at the timeline.
func (a *App) SawTimeline(ctx context.Context) {
	seen, _ := strconv.ParseInt(a.setting(ctx, ownerSeenKey), 10, 64)
	if a.nowMs()-seen < time.Minute.Milliseconds() {
		return
	}
	if err := a.setSetting(ctx, ownerSeenKey, strconv.FormatInt(a.nowMs(), 10)); err != nil {
		a.log.Warn("noting that the owner was here", "error", err)
	}
}

type CheckInDone struct {
	AsOf     string   `json:"as_of,omitempty" jsonschema:"the 'now' that check_in returned, so that anything newer is not marked as handled; the current time when left out"`
	Timeline bool     `json:"timeline,omitempty" jsonschema:"you went through everything new on the timeline"`
	Feedback []int64  `json:"feedback,omitempty" jsonschema:"ids of the feedback you have handled"`
	Left     []string `json:"left,omitempty" jsonschema:"URLs of posts in for_you that need no answer"`
}

func (a *App) CheckInDone(ctx context.Context, in CheckInDone) error {
	asOf := a.nowMs()
	if in.AsOf != "" {
		t, err := time.Parse(time.RFC3339, in.AsOf)
		if err != nil {
			return invalid("as_of must be an RFC 3339 time")
		}
		asOf = min(asOf, t.UnixMilli())
	}
	if in.Timeline {
		if err := a.setSetting(ctx, reviewedKey, wire.FormatTime(asOf)); err != nil {
			return err
		}
	}
	if err := a.leaveUnanswered(ctx, in.Left); err != nil {
		return err
	}
	if len(in.Feedback) > 0 {
		_, err := a.db.ExecContext(ctx, `DELETE FROM feedback WHERE id IN (`+placeholders(len(in.Feedback))+`)`, anys(in.Feedback)...)
		return err
	}
	return nil
}
